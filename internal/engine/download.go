package engine

import (
	"bytes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"usnfetch/internal/nntp"
	"usnfetch/internal/share"
)

// ---- checkpoint bitmap (same file format as the Python version: USNF1) ----------

var bitmapMagic = []byte("USNF1")

type Bitmap struct {
	path, ident string
	count       int64
	mu          sync.Mutex
	bits        []byte
	done        int64
	dirty       bool
}

func LoadBitmap(path string, count int64, ident string) *Bitmap {
	b := &Bitmap{path: path, ident: ident, count: count, bits: make([]byte, (count+7)/8)}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(raw, bitmapMagic) || len(raw) < 9 {
		return b
	}
	p := 5
	n := int(binary.LittleEndian.Uint32(raw[p:]))
	p += 4
	if len(raw) < p+n+8 || string(raw[p:p+n]) != ident || int64(binary.LittleEndian.Uint64(raw[p+n:])) != count {
		return b
	}
	copy(b.bits, raw[p+n+8:])
	for _, x := range b.bits {
		for ; x != 0; x &= x - 1 {
			b.done++
		}
	}
	return b
}

func (b *Bitmap) IsDone(i int64) bool { return b.bits[i>>3]&(1<<(i&7)) != 0 }

func (b *Bitmap) Mark(i int64) {
	b.mu.Lock()
	if b.bits[i>>3]&(1<<(i&7)) == 0 {
		b.bits[i>>3] |= 1 << (i & 7)
		b.done++
		b.dirty = true
	}
	b.mu.Unlock()
}

func (b *Bitmap) Done() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.done
}

// Reset forgets every segment marked done: the file they were written to is gone.
func (b *Bitmap) Reset() {
	b.mu.Lock()
	clear(b.bits)
	b.done, b.dirty = 0, true
	b.mu.Unlock()
}

// Save writes the checkpoint now, whether or not anything changed. An empty one isn't synced
// (a small file had three syncs to wait for): it claims nothing, and one left unreadable by a
// crash just starts the file again. One with segments done is (a resumed file's): it takes
// the place of the synced one, and losing it would start a big file over.
func (b *Bitmap) Save() error {
	b.mu.Lock()
	data := append([]byte(nil), b.bits...)
	durable := b.done > 0
	b.dirty = false
	b.mu.Unlock()
	return b.write(data, durable)
}

func (b *Bitmap) Flush() error { return b.FlushAfter(nil) }

// FlushAfter writes the checkpoint as it was before sync (the output file's Sync) ran: a
// segment marked while sync was writing the file out may not be on the disk yet, so it waits
// for the next checkpoint. A crash then never leaves a hole marked done.
func (b *Bitmap) FlushAfter(sync func() error) error {
	b.mu.Lock()
	if !b.dirty {
		b.mu.Unlock()
		return nil
	}
	data := append([]byte(nil), b.bits...)
	b.dirty = false
	b.mu.Unlock()
	if sync != nil {
		if err := sync(); err != nil {
			b.mu.Lock()
			b.dirty = true
			b.mu.Unlock()
			return err
		}
	}
	return b.write(data, true)
}

// write puts the checkpoint holding bits in place (synced first when durable); one not
// written is written by the next flush.
func (b *Bitmap) write(bits []byte, durable bool) error {
	var buf bytes.Buffer
	buf.Write(bitmapMagic)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(b.ident)))
	buf.WriteString(b.ident)
	_ = binary.Write(&buf, binary.LittleEndian, uint64(b.count))
	buf.Write(bits)
	tmp := b.path + ".tmp"
	err := func() error {
		f, err := os.Create(tmp)
		if err != nil {
			return err
		}
		if _, err := f.Write(buf.Bytes()); err != nil {
			f.Close()
			return err
		}
		if durable {
			_ = f.Sync()
		}
		f.Close()
		return os.Rename(tmp, b.path)
	}()
	if err != nil { // not on disk: the next flush writes it
		b.mu.Lock()
		b.dirty = true
		b.mu.Unlock()
	}
	return err
}

// ---- progress ------------------------------------------------------------------

type Stats struct {
	Total   int64
	bytes   atomic.Int64
	moved   atomic.Int64 // what Add brought in (bytes less what was done before it started)
	Missing atomic.Int64
	Errors  atomic.Int64
	Retries atomic.Int64
	Start   time.Time
	mu      sync.Mutex
	window  []sample
	tap     *Stats // what several files bring in, added up (Engine.Tap)
}

type sample struct {
	t time.Time
	n int64
}

func NewStats(total, already int64) *Stats {
	s := &Stats{Total: total, Start: time.Now()}
	s.bytes.Store(already)
	return s
}

func (s *Stats) Add(n int64) {
	if s.tap != nil {
		s.tap.Add(n)
	}
	s.bytes.Add(n)
	s.moved.Add(n)
	now := time.Now()
	s.mu.Lock()
	s.window = append(s.window, sample{now, n})
	for len(s.window) > 0 && now.Sub(s.window[0].t) > rateWindow {
		s.window = s.window[1:]
	}
	s.mu.Unlock()
}

func (s *Stats) Bytes() int64 { return s.bytes.Load() }

// addError, addMissing, addRetry: one more connection error, segment missing everywhere, or
// segment found at a backup provider; in the tap's counts too.
func (s *Stats) addError() {
	s.Errors.Add(1)
	if s.tap != nil {
		s.tap.Errors.Add(1)
	}
}

func (s *Stats) addMissing() {
	s.Missing.Add(1)
	if s.tap != nil {
		s.tap.Missing.Add(1)
	}
}

func (s *Stats) addRetry() {
	s.Retries.Add(1)
	if s.tap != nil {
		s.tap.Retries.Add(1)
	}
}

// Moved: the bytes this task fetched itself (Bytes less what was done before it started).
func (s *Stats) Moved() int64 { return s.moved.Load() }

// rateWindow: the speed is what came in over this long.
const rateWindow = 10 * time.Second

// Rate in bytes/second over the last 10 seconds, or since the start when that's sooner (at
// least a second). One sample is enough: slow downloads of small files add one now and then.
// Nothing in the last 10 seconds is 0, not the speed from before a stall.
func (s *Stats) Rate() float64 {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.window) > 0 && now.Sub(s.window[0].t) > rateWindow {
		s.window = s.window[1:]
	}
	if len(s.window) == 0 {
		return 0
	}
	var sum int64
	for _, w := range s.window {
		sum += w.n
	}
	return float64(sum) / max(min(rateWindow, now.Sub(s.Start)).Seconds(), 1)
}

// Task is anything a job runs that can be watched and stopped (Engine, PackFetcher).
type Task interface {
	Stop()
	Progress() (stats *Stats, phase string)
}

// ---- segmented file engine -----------------------------------------------------

// Result of one file.
type Result struct {
	File     string           `json:"file"`
	Out      string           `json:"out"`
	Size     int64            `json:"size"`
	Segments int64            `json:"segments"`
	Done     int64            `json:"done"`
	Missing  []int64          `json:"missing"`
	Failed   map[int64]string `json:"failed"`
	ElapsedS float64          `json:"elapsed_s"`
	AvgMiBps float64          `json:"avg_MiBps"`
	Complete bool             `json:"complete"`
	SHA256OK *bool            `json:"sha256_ok,omitempty"`
	SHA256   string           `json:"sha256,omitempty"`
	Fatal    string           `json:"fatal,omitempty"` // why the engine stopped itself (a full disk, the provider turning it away)
}

// refusals: how long the provider has turned every connection away with nothing fetched
// meanwhile. Providers say no for a moment when too many connections are open; one that keeps
// at it for refusedFor has turned the account down (it expired, say), and the download stops
// with that reason instead of trying again for ever.
type refusals struct {
	mu       sync.Mutex
	since    time.Time    // the first refusal since the last fetch that worked (zero: none)
	lastGood atomic.Int64 // UnixNano of the last fetch that worked
}

var refusedFor = 5 * time.Minute

func (r *refusals) good() { r.lastGood.Store(time.Now().UnixNano()) }

// refused notes err; true when it's a refusal and they have gone on for refusedFor.
func (r *refusals) refused(err error) bool {
	if !nntp.Refused(err) {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if r.since.IsZero() || r.lastGood.Load() > r.since.UnixNano() {
		r.since = now
	}
	return now.Sub(r.since) >= refusedFor
}

// oddReplies: an article the server answers oddly (not "here it is", not "no such article")
// is asked for again a few times, then counts as failed.
const oddReplies = 3

// Engine downloads one segmented file: every segment fetched by Message-ID over the
// pool's connections, decrypted, and written once at its final offset; a bitmap
// checkpoint makes any interruption resumable to the segment.
type Engine struct {
	Plan           *share.Plan
	Out            string
	Pool           *Pool
	Log            func(string)
	MissingRetries int
	RetryWait      time.Duration
	Verify         bool
	ProgressEvery  time.Duration
	MaxConns       int    // at most this many connections at once (0: as many as the accounts allow)
	Tap            *Stats // several files at once: what this one brings in counts there too
	Fetched        func() // called once its segments are all fetched (or it gave up), before the file is checked: its connections are free then
	Quiet          bool   // log only what goes wrong, with the file's name (one of a job's thousands of small files)
	bitmap         *Bitmap
	aead           cipher.AEAD
	stop           chan struct{}
	stopOnce       sync.Once
	stats          atomic.Pointer[Stats]
	phase          atomic.Value
	mu             sync.Mutex
	missing        []int64
	failed         map[int64]string
	fatal          string        // why it stopped itself (under mu)
	odd            map[int64]int // odd replies per segment (under mu)
	turned         refusals
	queue          *workQueue
}

func NewEngine(plan *share.Plan, out string, pool *Pool, log func(string)) (*Engine, error) {
	aead, err := NewAEAD(plan.Index.Key)
	if err != nil {
		return nil, err
	}
	first := ""
	if plan.Count > 0 {
		s, err := plan.Index.Segment(plan, 0)
		if err != nil {
			return nil, err
		}
		first = s.Msgids[0]
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s", plan.File.FileID, plan.File.Size, first)))
	e := &Engine{Plan: plan, Out: out, Pool: pool, Log: log, MissingRetries: 3, RetryWait: 60 * time.Second,
		ProgressEvery: 2 * time.Second, aead: aead, stop: make(chan struct{}), failed: map[int64]string{}, odd: map[int64]int{}}
	e.bitmap = LoadBitmap(out+".usnfetch", plan.Count, hex.EncodeToString(sum[:]))
	e.phase.Store("starting")
	return e, nil
}

func (e *Engine) Stop() { e.stopOnce.Do(func() { close(e.stop) }) }
func (e *Engine) stopped() bool {
	select {
	case <-e.stop:
		return true
	default:
		return false
	}
}

// logf logs a line; a quiet engine's say which file they're about.
func (e *Engine) logf(f string, a ...any) {
	if e.Log != nil {
		s := fmt.Sprintf(f, a...)
		if e.Quiet {
			s = e.Plan.File.Path + ": " + s
		}
		e.Log(s)
	}
}

func (e *Engine) Progress() (*Stats, string) { return e.stats.Load(), e.phase.Load().(string) }

type workQueue struct {
	mu     sync.Mutex
	bm     *Bitmap
	cursor int64
	retry  []int64
}

func (q *workQueue) next() (int64, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if n := len(q.retry); n > 0 {
		i := q.retry[0]
		q.retry = q.retry[1:]
		return i, true
	}
	for q.cursor < q.bm.count {
		i := q.cursor
		q.cursor++
		if !q.bm.IsDone(i) {
			return i, true
		}
	}
	return 0, false
}

func (q *workQueue) put(i ...int64) {
	q.mu.Lock()
	q.retry = append(q.retry, i...)
	q.mu.Unlock()
}

func (e *Engine) worker(id int, f *os.File, acct *nntp.Account, st *Stats, wg *sync.WaitGroup) {
	defer wg.Done()
	var conn *nntp.Conn
	defer func() {
		if conn != nil {
			e.Pool.Put(conn)
		}
	}()
	backoff := time.Second
	for !e.stopped() {
		i, ok := e.queue.next()
		if !ok {
			return
		}
		seg, err := e.Plan.Index.Segment(e.Plan, i)
		if err != nil {
			e.mu.Lock()
			e.failed[i] = err.Error()
			e.mu.Unlock()
			continue
		}
		if conn == nil {
			if conn, err = e.Pool.Get(acct); errors.Is(err, nntp.ErrBusy) {
				conn = nil
				e.queue.put(i) // every connection is taken (other downloads, a preview): just try again
				continue
			} else if err != nil {
				conn = nil
				st.addError()
				e.queue.put(i)
				if e.turned.refused(err) {
					e.giveUp("the provider keeps turning the connection away: " + err.Error())
					return
				}
				if st.Errors.Load()%50 == 1 {
					e.logf("worker %d: %v (reconnecting)", id, err)
				}
				e.sleep(backoff)
				backoff = min(backoff*2, 30*time.Second)
				continue
			}
		}
		if !DownloadLimit.Wait(e.stop, seg.Size) {
			e.queue.put(i)
			continue
		}
		data, err := FetchAndDecrypt(conn, seg, e.aead, true)
		var odd *nntp.ReplyError
		if errors.As(err, &odd) {
			e.mu.Lock()
			e.odd[i]++
			again := e.odd[i] < oddReplies
			e.mu.Unlock()
			if again { // the connection is still in step: ask again after a pause
				e.queue.put(i)
				e.sleep(backoff)
				backoff = min(backoff*2, 30*time.Second)
				continue
			}
		} else if err != nil && !IsArticleErr(err) { // connection trouble: drop it, put the segment back, back off
			st.addError()
			e.queue.put(i)
			conn.Close()
			conn = nil
			if st.Errors.Load()%50 == 1 {
				e.logf("worker %d: %v (reconnecting)", id, err)
			}
			e.sleep(backoff)
			backoff = min(backoff*2, 30*time.Second)
			continue
		}
		backoff = time.Second
		if err != nil { // absent or corrupt on every copy here: another provider may have it intact
			if len(e.Pool.Accounts.Backup) > 0 {
				data = e.Pool.BackupFetch(seg, e.aead, true, e.stop)
			}
			if data == nil {
				e.mu.Lock()
				if errors.Is(err, nntp.ErrMissing) {
					e.missing = append(e.missing, i)
					st.addMissing()
				} else {
					e.failed[i] = err.Error()
				}
				e.mu.Unlock()
				continue
			}
			st.addRetry()
		}
		if _, err := f.WriteAt(data, seg.Offset); err != nil {
			e.mu.Lock()
			e.failed[i] = "write: " + err.Error()
			e.mu.Unlock()
			e.giveUp("can't write the file: " + err.Error())
			return
		}
		e.bitmap.Mark(i)
		e.turned.good()
		st.Add(int64(len(data)))
		if conn.Yield() { // a preview or a check is waiting for a connection: give this one back
			conn.Close()
			conn = nil
		}
	}
}

// giveUp stops the engine for a reason that would stop every later segment too.
func (e *Engine) giveUp(why string) {
	e.mu.Lock()
	if e.fatal == "" {
		e.fatal = why
	}
	e.mu.Unlock()
	e.logf("stopping: %s", why)
	e.Stop()
}

func (e *Engine) sleep(d time.Duration) {
	select {
	case <-e.stop:
	case <-time.After(d):
	}
}

func (e *Engine) runWorkers(f *os.File, n int, st *Stats) {
	// every connection's account, in turn; this file's workers take the next n of them (a
	// file of one segment doesn't always go to the first account)
	slots := e.Pool.Accounts.Slots(e.Pool.Accounts.Connections())
	off := int(e.Pool.turn.Add(int64(n))-int64(n)) % len(slots)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go e.worker(i, f, slots[(off+i)%len(slots)], st, &wg)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	flush := time.NewTicker(5 * time.Second)
	prog := time.NewTicker(e.ProgressEvery)
	defer flush.Stop()
	defer prog.Stop()
	total, count := e.Plan.File.Size, e.Plan.Count
	for {
		select {
		case <-done:
			return
		case <-flush.C:
			_ = e.bitmap.FlushAfter(f.Sync)
		case <-prog.C:
			if e.Quiet {
				continue
			}
			r := st.Rate()
			eta := "--:--"
			if r > 0 {
				eta = fmtETA(float64(total-st.Bytes()) / r)
			}
			pct := 100.0
			if total > 0 {
				pct = 100 * float64(st.Bytes()) / float64(total)
			}
			e.logf("%6.2f%%  %9.2f/%.2f GiB  %7.1f MiB/s  eta %s  missing %d  conn-errors %d  left %d",
				pct, float64(st.Bytes())/(1<<30), float64(total)/(1<<30), r/(1<<20), eta, st.Missing.Load(), st.Errors.Load(), count-e.bitmap.Done())
		}
	}
}

// Run downloads the file and returns its result.
func (e *Engine) Run() Result {
	p := e.Plan
	total, n := p.File.Size, p.Count
	if !e.Quiet {
		e.logf("file: %s  %.2f GiB  %d segments x %d B", p.File.Path, float64(total)/(1<<30), n, p.Index.SegmentSize)
	}
	e.phase.Store("preallocating")
	t0 := time.Now()
	res := Result{File: p.File.Path, Out: e.Out, Size: total, Segments: n, Failed: map[int64]string{}, Missing: []int64{}}
	if !wholeSize(e.Out, total) && e.bitmap.Done() > 0 {
		e.logf("resume: the file was gone or not its full size, so it starts again")
		e.bitmap.Reset()
	}
	// the checkpoint is on disk for as long as the file is unfinished, from before the file is
	// made: a file without one beside it is a finished file (the job's "already on disk"
	// check), so one that couldn't be made or written must never be left without it
	if err := e.bitmap.Save(); err != nil {
		res.Failed[-1] = "writing its checkpoint: " + err.Error()
		return res
	}
	f, _, err := preallocate(e.Out, total, e.logf)
	if err != nil {
		res.Failed[-1] = err.Error()
		return res
	}
	defer f.Close()
	if !e.Quiet {
		e.logf("preallocated %.2f GiB sparse file in %.1fs: %s", float64(total)/(1<<30), time.Since(t0).Seconds(), e.Out)
	}
	done0 := e.bitmap.Done()
	var doneBytes int64
	if done0 > 0 {
		doneBytes = p.Index.DoneBytes(p, e.bitmap.IsDone, done0)
		e.logf("resume: %d segments already on disk (%.2f GiB)", done0, float64(doneBytes)/(1<<30))
	}
	st := NewStats(total, doneBytes)
	if e.Tap != nil { // its bytes are in the tap's for as long as it runs
		st.tap = e.Tap
		e.Tap.bytes.Add(doneBytes)
		defer func() { e.Tap.bytes.Add(-st.Bytes()) }()
	}
	e.stats.Store(st)
	e.queue = &workQueue{bm: e.bitmap}
	left := n - done0
	nconn := 0
	if left > 0 {
		nconn = int(max(1, min(int64(e.Pool.Accounts.Connections()), left)))
		if e.MaxConns > 0 {
			nconn = min(nconn, e.MaxConns)
		}
	}
	e.phase.Store("downloading")
	if !e.Quiet {
		e.logf("started %d connection(s) (%s); %d segments to fetch", nconn, e.Pool.Accounts.Describe(), left)
	}
	if nconn > 0 {
		e.runWorkers(f, nconn, st)
	}
	for round := 1; len(e.missing) > 0 && round <= e.MissingRetries && !e.stopped(); round++ {
		_ = e.bitmap.FlushAfter(f.Sync) // what's in is kept while it waits
		idxs := uniq(e.missing)
		e.missing = nil
		wait := min(e.RetryWait*time.Duration(round), 300*time.Second)
		e.phase.Store(fmt.Sprintf("waiting %ds to retry %d missing", int(wait.Seconds()), len(idxs)))
		e.logf("%d segment(s) missing on every copy; retry pass %d/%d in %ds", len(idxs), round, e.MissingRetries, int(wait.Seconds()))
		select {
		case <-e.stop:
		case <-time.After(wait):
		}
		if e.stopped() {
			e.missing = idxs
			break
		}
		e.phase.Store("retrying missing")
		e.queue.put(idxs...)
		e.runWorkers(f, min(8, len(idxs)), st)
	}
	// the connections can go to the next files now: what's left is the disk's (writing the file
	// out, and reading a big one back for its SHA-256, a minute)
	if e.Fetched != nil {
		e.Fetched()
	}
	res.Done = e.bitmap.Done()
	res.Missing = uniq(e.missing)
	for k, v := range e.failed {
		res.Failed[k] = v
	}
	res.Fatal = e.fatal
	el := time.Since(st.Start).Seconds()
	res.ElapsedS = float64(int(el*10)) / 10
	res.AvgMiBps = float64(int(float64(st.Bytes()-doneBytes)/(1<<20)/max(el, 1e-9)*100)) / 100
	res.Complete = res.Done == n
	whole := res.Complete && len(res.Missing) == 0 && len(res.Failed) == 0
	if whole {
		// all in: the file is written out, and its checkpoint isn't written again only to be
		// removed once the file checks out (a crash before then resumes from the one there,
		// which is behind, never ahead)
		if err := f.Sync(); err != nil {
			res.Failed[-1] = "writing it out: " + err.Error()
			res.Complete, whole = false, false
		}
	} else {
		_ = e.bitmap.FlushAfter(f.Sync)
	}
	if res.Complete && e.Verify && p.File.SHA256 != "" {
		e.phase.Store("verifying sha256")
		if !e.Quiet {
			e.logf("verifying SHA-256 of output…")
		}
		sum, err := fileSHA256(f)
		ok := err == nil && sum == lower(p.File.SHA256)
		res.SHA256OK, res.SHA256 = &ok, sum
	}
	switch {
	case res.SHA256OK != nil && !*res.SHA256OK:
		// every segment is in but the file is wrong: it downloads again next time, and keeps a
		// checkpoint meanwhile so it isn't taken for a finished file
		e.bitmap.Reset()
		_ = e.bitmap.Save()
	case whole:
		_ = os.Remove(e.bitmap.path)
	}
	return res
}

// wholeSize: path is there at its full size (or isn't a regular file), so what's in it is
// kept; anything else starts again (preallocate's fresh).
func wholeSize(path string, total int64) bool {
	st, err := os.Stat(path)
	return err == nil && (!st.Mode().IsRegular() || st.Size() == total)
}

func fileSHA256(f *os.File) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, 1<<62)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func uniq(a []int64) []int64 {
	m := map[int64]bool{}
	out := []int64{}
	for _, x := range a {
		if !m[x] {
			m[x] = true
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func fmtETA(s float64) string {
	if s <= 0 || s != s || s > 1e9 {
		return "--:--"
	}
	t := int(s)
	return fmt.Sprintf("%d:%02d:%02d", t/3600, t/60%60, t%60)
}

// preallocate opens (or creates) the output at its full size without writing it: a
// sparse file on NTFS (set sparse, then set the end of file) and on Linux filesystems.
// fresh: the file wasn't there at its full size, so nothing in it is from before.
func preallocate(path string, total int64, logf func(string, ...any)) (f *os.File, fresh bool, err error) {
	st, err := os.Stat(path)
	exists := err == nil
	f, err = os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, false, err
	}
	if exists && (!st.Mode().IsRegular() || st.Size() == total) {
		return f, false, nil
	}
	if err := setSparse(f); err != nil {
		logf("note: filesystem refused the sparse attribute (%v); extends may zero-fill", err)
	}
	if err := f.Truncate(total); err != nil {
		f.Close()
		if !exists { // made here: not left behind empty
			_ = os.Remove(path)
		}
		return nil, false, err
	}
	return f, true, nil
}

// Stopped reports whether Stop was called.
func (e *Engine) Stopped() bool { return e.stopped() }
