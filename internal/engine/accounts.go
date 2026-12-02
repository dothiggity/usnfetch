// Package engine downloads share files: segmented files written once at their final
// offsets with a resumable checkpoint, packed small files, availability checks and
// on-demand range reads, over one or more Usenet accounts.
package engine

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"usnfetch/internal/nntp"
	"usnfetch/internal/share"
	"usnfetch/internal/yenc"
)

// AccountSet orders the accounts by priority, as SABnzbd does with its servers: the
// accounts with the best (lowest) priority number share the downloading, each up to its own
// connection count; the others are asked, best priority first, only for articles that are
// missing or corrupt on every copy at the accounts above them.
type AccountSet struct {
	Primary []*nntp.Account // the top priority group
	Backup  []*nntp.Account // everything else, by priority
}

func NewAccountSet(accts []*nntp.Account) (*AccountSet, error) {
	if len(accts) == 0 {
		return nil, errors.New("no Usenet account configured (Settings)")
	}
	sorted := append([]*nntp.Account{}, accts...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Priority < sorted[j].Priority })
	s := &AccountSet{}
	for _, a := range sorted {
		a.Backup = a.Priority > sorted[0].Priority
		if a.Backup {
			s.Backup = append(s.Backup, a)
		} else {
			s.Primary = append(s.Primary, a)
		}
	}
	return s, nil
}

func (s *AccountSet) All() []*nntp.Account {
	return append(append([]*nntp.Account{}, s.Primary...), s.Backup...)
}

func (s *AccountSet) Connections() int {
	n := 0
	for _, a := range s.Primary {
		n += max(1, a.Connections)
	}
	return n
}

// Slots: n worker slots spread over the primaries in proportion to their connection counts.
func (s *AccountSet) Slots(n int) []*nntp.Account {
	left := map[*nntp.Account]int{}
	for _, a := range s.Primary {
		left[a] = max(1, a.Connections)
	}
	var out []*nntp.Account
	for len(out) < n {
		added := false
		for _, a := range s.Primary {
			if left[a] > 0 && len(out) < n {
				out = append(out, a)
				left[a]--
				added = true
			}
		}
		if !added {
			break
		}
	}
	if len(out) == 0 {
		out = s.Primary[:1]
	}
	return out
}

func (s *AccountSet) Describe() string {
	var p []string
	for _, a := range s.Primary {
		p = append(p, fmt.Sprintf("%s x%d", a.Label(), a.Connections))
	}
	out := strings.Join(p, ", ")
	if len(s.Backup) > 0 {
		var b []string
		for _, a := range s.Backup {
			b = append(b, fmt.Sprintf("%s (priority %d)", a.Label(), a.Priority))
		}
		out += "; if those lack an article: " + strings.Join(b, ", ")
	}
	return out
}

// DialTimeout for article connections.
var DialTimeout = 60 * time.Second

// Pool keeps idle connections per account between files and jobs.
type Pool struct {
	Accounts *AccountSet
	Bulk     bool // a download's pool: its connections give way to other uses (nntp budget)
	mu       sync.Mutex
	idle     map[*nntp.Account][]idleConn
	backup   map[*nntp.Account]chan struct{}
	reaping  bool          // the idle-connection reaper is running
	closed   chan struct{} // closed by Close: stops the reaper
	idleMax  time.Duration // IdleMax when the pool was made (a test may shorten its own)
	turn     atomic.Int64  // where the next file's workers start in Slots (files side by side spread over the accounts)
}

type idleConn struct {
	c     *nntp.Conn
	since time.Time
}

// IdleMax: a connection idle longer than this is not reused. Servers drop idle
// connections without a word, and the first write on one then fails.
var IdleMax = 50 * time.Second

func NewPool(s *AccountSet) *Pool {
	p := &Pool{Accounts: s, idle: map[*nntp.Account][]idleConn{}, backup: map[*nntp.Account]chan struct{}{}, closed: make(chan struct{}), idleMax: IdleMax}
	for _, a := range s.Backup {
		p.backup[a] = make(chan struct{}, max(1, a.Connections))
	}
	return p
}

func (p *Pool) Get(a *nntp.Account) (*nntp.Conn, error) {
	if a == nil {
		a = p.Accounts.Primary[0]
	}
	// the one idle longest that hasn't sat too long: the connections take turns (the one put
	// back last is often the slowest of a file's, and would otherwise take every small file)
	p.mu.Lock()
	l := p.idle[a]
	k := 0
	for k < len(l) && time.Since(l[k].since) > p.idleMax {
		k++
	}
	stale := append([]idleConn{}, l[:k]...)
	var c *nntp.Conn
	if k < len(l) {
		c, p.idle[a] = l[k].c, l[k+1:]
	} else {
		p.idle[a] = nil
	}
	p.mu.Unlock()
	for _, x := range stale {
		x.c.Close()
	}
	if c != nil {
		return c, nil
	}
	return p.dial(a)
}

func (p *Pool) dial(a *nntp.Account) (*nntp.Conn, error) {
	if p.Bulk {
		return nntp.DialBulk(a, DialTimeout)
	}
	return nntp.Dial(a, DialTimeout)
}

// Put keeps a connection for reuse, unless some dial is waiting for a place in the provider's
// connection budget: an idle connection holds its place, so it is closed and the place goes
// to the dial waiting for it (otherwise that dial could wait out its time for nothing).
func (p *Pool) Put(c *nntp.Conn) {
	if c.Contended() {
		c.Close()
		return
	}
	p.mu.Lock()
	if !p.reaping {
		p.reaping = true
		go p.reap()
	}
	p.idle[c.Account] = append(p.idle[c.Account], idleConn{c, time.Now()})
	p.mu.Unlock()
}

// DropIdle closes an account's idle connections (after one of them turned out dead).
func (p *Pool) DropIdle(a *nntp.Account) {
	p.mu.Lock()
	l := p.idle[a]
	p.idle[a] = nil
	p.mu.Unlock()
	for _, x := range l {
		x.c.Close()
	}
}

// reap closes connections idle past IdleMax (they could not be reused anyway, and each holds a
// place in its provider's connection budget) until the pool is closed.
func (p *Pool) reap() {
	t := time.NewTicker(max(p.idleMax/5, 10*time.Millisecond))
	defer t.Stop()
	for {
		select {
		case <-p.closed:
			return
		case <-t.C:
		}
		var stale []*nntp.Conn
		p.mu.Lock()
		for a, l := range p.idle {
			keep := l[:0]
			for _, x := range l {
				if time.Since(x.since) > p.idleMax {
					stale = append(stale, x.c)
				} else {
					keep = append(keep, x)
				}
			}
			p.idle[a] = keep
		}
		p.mu.Unlock()
		for _, c := range stale {
			c.Close()
		}
	}
}

func (p *Pool) Close() {
	p.mu.Lock()
	idle := p.idle
	p.idle = map[*nntp.Account][]idleConn{}
	select {
	case <-p.closed:
	default:
		close(p.closed)
	}
	p.mu.Unlock()
	for _, l := range idle {
		for _, x := range l {
			x.c.Close()
		}
	}
}

// ErrCorrupt: every copy of the article that exists failed its checks.
var ErrCorrupt = errors.New("article corrupt on every copy")

// NewAEAD for a share's folder key.
func NewAEAD(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// FetchAndDecrypt fetches one segment's article and AES-GCM-opens it: primary first,
// then the redundancy copies. A missing article, a yEnc/size error or a GCM tag
// failure on one copy falls through to the next. Errors: nntp.ErrMissing when every
// copy is absent, ErrCorrupt when the ones present are damaged, else a connection error.
func FetchAndDecrypt(c *nntp.Conn, seg share.Segment, aead cipher.AEAD, checkSize bool) ([]byte, error) {
	if len(seg.Nonce) != aead.NonceSize() { // aead.Open panics on any other length
		return nil, fmt.Errorf("%w: the index gives this segment a %d-byte nonce, not %d", ErrCorrupt, len(seg.Nonce), aead.NonceSize())
	}
	var last error = nntp.ErrMissing
	for _, m := range seg.Msgids {
		body, err := c.Body(m)
		if errors.Is(err, nntp.ErrMissing) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ct, _, err := yenc.Decode(body)
		if err != nil {
			last = fmt.Errorf("%w: <%s>: %v", ErrCorrupt, m, err)
			continue
		}
		if checkSize && int64(len(ct)) != seg.Size {
			last = fmt.Errorf("%w: ciphertext %d B, expected %d B from <%s>", ErrCorrupt, len(ct), seg.Size, m)
			continue
		}
		pt, err := aead.Open(ct[:0], seg.Nonce, append(ct, seg.Tag...), nil)
		if err != nil {
			last = fmt.Errorf("%w: AES-GCM tag failure on <%s>", ErrCorrupt, m)
			continue
		}
		return pt, nil
	}
	return nil, last
}

// IsArticleErr: the article is unusable (missing/corrupt), as opposed to the connection.
func IsArticleErr(err error) bool {
	return errors.Is(err, nntp.ErrMissing) || errors.Is(err, ErrCorrupt)
}

// BackupFetch asks the backup accounts for a segment the primaries could not supply. stop
// (may be nil) ends the wait for a backup connection.
func (p *Pool) BackupFetch(seg share.Segment, aead cipher.AEAD, checkSize bool, stop <-chan struct{}) []byte {
	for _, a := range p.Accounts.Backup {
		sem := p.backup[a]
		select {
		case sem <- struct{}{}:
		case <-stop:
			return nil
		}
		data := func() []byte {
			defer func() { <-sem }()
			for try := 0; try < 2; try++ { // a pooled connection the server dropped fails on first use: once more on a new one
				c, err := p.Get(a)
				if err != nil {
					return nil
				}
				data, err := FetchAndDecrypt(c, seg, aead, checkSize)
				if err == nil || IsArticleErr(err) {
					p.Put(c)
					return data
				}
				c.Close()
				p.DropIdle(a)
			}
			return nil
		}()
		if data != nil {
			return data
		}
	}
	return nil
}
