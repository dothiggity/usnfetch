// Package web serves the browser UI and its JSON API.
package web

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/http/pprof" // its handlers are mounted under /api/debug/pprof (the default mux it also fills is never served)
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/pbkdf2"

	"usnfetch/internal/app"
	"usnfetch/internal/catalog"
	"usnfetch/internal/engine"
	"usnfetch/internal/extract"
	"usnfetch/internal/nntp"
	"usnfetch/internal/share"
)

const (
	cookieName  = "usnf_session"
	sessionDays = 30
	idleClose   = 30 * time.Minute
)

// Server is the web app.
type Server struct {
	Version string
	M       *app.Manager
	Cat     *app.Catalog
	Static  fs.FS
	DevDir  string // serve the UI from this folder instead (design iteration)
	Restart func() // set when usnfetch can restart itself (tray mode); nil otherwise
	// DataFrom: what chose the data folder (flag, env, portable, beside, default, exe), for Settings;
	// DataUsual: the per-user folder it would be in by default ("" when there isn't one)
	DataFrom, DataUsual string

	cache     *engine.SegmentCache
	smu       sync.Mutex
	sessions  map[string]*session
	streamMu  sync.Mutex
	streamKey string
	pool      *engine.Pool
	sem       chan struct{}
	mux       *http.ServeMux
	lc        linkChecks         // link checks of catalog entries
	games     listCache[gameSet] // game lists for the game search (games.go)
	bios      listCache[biosSet] // BIOS lists for the BIOS search (bios.go)
	sels      selCache           // what downloads picked, worked out a moment ago (selcache.go)
	insideMu  sync.Mutex         // one share's contents worked out at a time (inside.go)
	tallies   tallies            // how many files each download folder holds, folder by folder (local.go)
	loginOnce sync.Once
	loginSlot chan struct{} // one password check at a time (loginTurn)
}

type session struct {
	mu       sync.Mutex
	ID, Link string
	Title    string
	State    string // loading | ready | error | password
	Error    string
	Code     string // with State "error": "no_provider" when there is no provider to load it from
	Log      []string
	Index    *share.Index
	Check    any
	Checking bool
	Fetching bool   // fetching the full index (the share was opened from its saved file list)
	FetchErr string // why the last fetch of the full index failed
	stopFet  func() // gives that fetch up (Stop on the share page); safe to call more than once
	LastUsed time.Time
	art      map[string]*artIndex // gallery artwork per game folder kind (gallery.go)
	password string               // the share password it was opened with (to fetch the full index later)
	meter    *share.Meter         // while its index is fetched: how far (progressJSON)
	out      func(string)         // the app's log (the System page): every line goes there too
	closed   chan struct{}        // closed by closeSession: an index still being fetched for it is given up
	once     sync.Once
}

// gone: the channel a fetch for this session stops on (nil, never, for one made without it).
func (s *session) gone() <-chan struct{} { return s.closed }

var progressRE = regexp.MustCompile(`\((\d+)%\)`)

// measure: a meter for fetching the share's index, shown with the share while it runs (until
// measured).
func (s *session) measure() *share.Meter {
	m := &share.Meter{}
	s.mu.Lock()
	s.meter = m
	s.mu.Unlock()
	return m
}

func (s *session) measured() {
	s.mu.Lock()
	s.meter = nil
	s.mu.Unlock()
}

// progressJSON: how far fetching an index is (bytes of it of the total, and bytes a second),
// nil when nothing is being fetched or its size isn't known yet.
func progressJSON(m *share.Meter) map[string]any {
	done, total, rate := m.Progress()
	if total <= 0 {
		return nil
	}
	return map[string]any{"done": done, "total": total, "rate": rate, "saving": m.Saving()}
}

// log: what happens with the share, kept with it (for the API) and in the app's log,
// with the share's name in front. The web app shows its own progress, not these lines.
func (s *session) log(m string) {
	s.mu.Lock()
	s.Log = append(s.Log, time.Now().Format("[15:04:05] ")+m)
	if len(s.Log) > 200 {
		s.Log = s.Log[len(s.Log)-200:]
	}
	title, out := s.Title, s.out
	s.mu.Unlock()
	if pm := progressRE.FindStringSubmatch(m); pm != nil && pm[1] != "100" {
		out = nil // a step of its progress ("shard 12/40 (30%)"): not in the app's log, only the last
	}
	if out != nil {
		if r := []rune(title); len(r) > 48 {
			title = string(r[:47]) + "…"
		} else if title == "" {
			title = "share " + s.ID
		}
		out(title + ": " + m)
	}
}

func New(version string, m *app.Manager, cat *app.Catalog, static fs.FS, devDir string) *Server {
	s := &Server{Version: version, M: m, Cat: cat, Static: static, DevDir: devDir, cache: engine.NewSegmentCache(128 << 20),
		sessions: map[string]*session{}, mux: http.NewServeMux()}
	if m.Settings.Web.Secret == "" {
		m.Settings.Web.Secret = app.RandomID(32)
		_ = m.SaveSettings()
	}
	s.routes()
	m.OnIndexed(s.indexed) // a download's share gets its game list too (inside.go)
	go s.janitor()
	go func() { // links nothing is known about yet get the link check, a moment after startup
		time.Sleep(10 * time.Second)
		s.checkUncheckedLinks()
		time.Sleep(10 * time.Second)
		s.fillInside() // what's inside the shares opened before that was worked out
	}()
	return s
}

// ---- helpers ----

type apiError struct {
	status    int
	code, msg string
}

func (e *apiError) Error() string { return e.msg }
func fail(status int, msg, code string) *apiError {
	if code == "" {
		code = "error"
	}
	return &apiError{status, code, msg}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		writeJSON(w, ae.status, map[string]any{"detail": map[string]string{"error": ae.code, "message": ae.msg}})
		return
	}
	writeJSON(w, 500, map[string]any{"detail": map[string]string{"error": "error", "message": err.Error()}})
}

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

func (s *Server) api(pattern string, h handler) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		v, err := h(w, r)
		// a body the handler had no use for is read now: when the client asked for the
		// connection to close (scripts do, browsers don't), Go closes it with the body unread,
		// and a socket closed with unread data is reset, the reply lost on its way
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 64<<10))
		if err != nil {
			writeErr(w, err)
			return
		}
		if v != nil {
			writeJSON(w, 200, v)
		}
	})
}

// maxBody: the most a request may send. An opened or pasted link list (a saved web page,
// say) is the biggest thing the web app sends; past this the body reads as empty.
const maxBody = 128 << 20

func body(r *http.Request) map[string]any { return bodyMax(r, maxBody) }

func bodyMax(r *http.Request, n int64) map[string]any {
	m := map[string]any{}
	_ = json.NewDecoder(io.LimitReader(r.Body, n)).Decode(&m)
	return m
}

// loginTurn waits up to 5 s for the one password check allowed at a time: PBKDF2 is slow
// on purpose, so tries can't be run side by side, and a failed one holds it for a second.
func (s *Server) loginTurn() bool {
	s.loginOnce.Do(func() { s.loginSlot = make(chan struct{}, 1) })
	t := time.NewTimer(5 * time.Second)
	defer t.Stop()
	select {
	case s.loginSlot <- struct{}{}:
		return true
	case <-t.C:
		return false
	}
}

func str(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func num(v any, d int) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		if n, err := strconv.Atoi(x); err == nil {
			return n
		}
	}
	return d
}

func strList(v any) []string {
	out := []string{}
	if l, ok := v.([]any); ok {
		for _, x := range l {
			out = append(out, str(x))
		}
	}
	return out
}

// isLoopback: the request comes from this computer. One a proxy passed on says who it's for
// (X-Forwarded-For and the like): that's someone else, whatever address the proxy has.
func isLoopback(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "Forwarded", "X-Real-Ip", "X-Forwarded-Host"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// ---- auth ----

func HashPassword(pw string) string {
	salt := []byte(app.RandomID(8))[:16]
	iters := 200000
	dk := pbkdf2.Key([]byte(pw), salt, iters, 32, sha256.New)
	return fmt.Sprintf("pbkdf2$%d$%s$%s", iters, hex.EncodeToString(salt), hex.EncodeToString(dk))
}

func CheckPassword(pw, stored string) bool {
	p := strings.Split(stored, "$")
	if len(p) != 4 {
		return false
	}
	iters, _ := strconv.Atoi(p[1])
	salt, err1 := hex.DecodeString(p[2])
	want, err2 := hex.DecodeString(p[3])
	if err1 != nil || err2 != nil || iters <= 0 {
		return false
	}
	got := pbkdf2.Key([]byte(pw), salt, iters, len(want), sha256.New)
	return hmac.Equal(got, want)
}

func (s *Server) sign(payload string) string {
	key, _ := hex.DecodeString(s.M.Settings.Web.Secret)
	m := hmac.New(sha256.New, key)
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Server) makeSession() string {
	b, _ := json.Marshal(map[string]int64{"exp": time.Now().Add(sessionDays * 24 * time.Hour).Unix()})
	p := base64.URLEncoding.EncodeToString(b)
	return p + "." + s.sign(p)
}

func (s *Server) sessionOK(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	p, sig, ok := strings.Cut(c.Value, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.sign(p))) {
		return false
	}
	raw, err := base64.URLEncoding.DecodeString(p)
	if err != nil {
		return false
	}
	var v struct{ Exp int64 }
	return json.Unmarshal(raw, &v) == nil && v.Exp > time.Now().Unix()
}

func (s *Server) setCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: s.makeSession(), Path: "/", MaxAge: sessionDays * 86400, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

// ServeHTTP: auth guard, then the routes.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	pageHeaders(w.Header(), strings.HasPrefix(p, "/api/"))
	if e := s.guard(r); e != nil { // guard.go
		if strings.HasPrefix(p, "/api/") {
			writeErr(w, e)
		} else {
			http.Error(w, e.msg, e.status)
		}
		return
	}
	if strings.HasPrefix(p, "/api/") && p != "/api/session" && p != "/api/login" {
		if s.M.Settings.Web.PasswordHash != "" {
			if !s.sessionOK(r) {
				writeJSON(w, 401, map[string]any{"detail": map[string]string{"error": "login", "message": "log in"}})
				return
			}
		} else if !isLoopback(r) {
			writeJSON(w, 403, map[string]any{"detail": map[string]string{"error": "no_password", "message": "Set a web password on the machine running usnfetch (Settings → Web access) before using it from another computer."}})
			return
		}
	}
	if !strings.HasPrefix(p, "/api/") || p == "/api/session" {
		w.Header().Set("Cache-Control", "no-store")
	}
	s.mux.ServeHTTP(w, r)
}

// ---- share sessions ----

// startCheck STATs a sample of the share's articles at every account in the background (one
// check at a time per share) and keeps the result with the share's details.
func (s *Server) startCheck(ss *session, ix *share.Index, sample int) {
	ss.mu.Lock()
	start := !ss.Checking
	ss.Checking = true
	ss.mu.Unlock()
	if start {
		go s.runCheck(ss, ix, sample)
	}
}

// runCheck is startCheck's work; the caller has set ss.Checking.
func (s *Server) runCheck(ss *session, ix *share.Index, sample int) {
	var res any
	accts, err := s.M.Accounts()
	if err == nil {
		var a *engine.Availability
		if a, err = engine.CheckAvailability(ix, accts, sample, 8); err == nil {
			res = a
		}
	}
	if err != nil {
		res = map[string]any{"verdict": "error", "error": err.Error(), "checked_at": float64(time.Now().UnixNano()) / 1e9, "accounts": []any{}}
	}
	if info := s.M.Store.ShareInfo(ss.Link); info != nil {
		b, _ := json.Marshal(res)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		// a check that could not run (no connection free, say) keeps an earlier real result
		// as the share's Health; the share page still shows what just happened
		if old, _ := info["check"].(map[string]any); m["verdict"] != "error" || old == nil || old["verdict"] == "error" {
			info["check"] = m
			_ = s.M.Store.SetShareInfo(ss.Link, info)
		}
	}
	ss.mu.Lock()
	ss.Check, ss.Checking = res, false
	ss.mu.Unlock()
}

// autoCheckAge: opening a share checks its availability when the last check is older.
const autoCheckAge = 7 * 24 * time.Hour

// needsCheck: no availability check yet, a failed one, or one older than autoCheckAge.
func needsCheck(info map[string]any) bool {
	ck, _ := info["check"].(map[string]any)
	if ck == nil || ck["verdict"] == "error" {
		return true
	}
	at, _ := ck["checked_at"].(float64)
	return time.Since(time.Unix(int64(at), 0)) > autoCheckAge
}

func (s *Server) openShare(link, title, password string) (*session, error) {
	link = s.sameShare(strings.TrimSpace(link), nil) // the link already known for this share (samelink.go)
	if _, err := share.ParseLink(link); err != nil {
		return nil, fail(400, err.Error(), "bad_link")
	}
	id := app.LinkID(link)
	s.smu.Lock()
	if old := s.sessions[id]; old != nil {
		old.mu.Lock()
		st := old.State
		old.mu.Unlock()
		if (st == "loading" || st == "ready") && password == "" {
			old.LastUsed = time.Now()
			s.smu.Unlock()
			return old, nil
		}
		s.closeSession(old)
	}
	if title == "" {
		if info := s.M.Store.ShareInfo(link); info != nil {
			title = str(info["name"])
		}
	}
	ss := &session{ID: id, Link: link, Title: title, State: "loading", LastUsed: time.Now(), password: password, out: s.M.Log, closed: make(chan struct{})}
	s.sessions[id] = ss
	s.smu.Unlock()
	go s.loadShare(ss, password)
	return ss, nil
}

func (s *Server) loadShare(ss *session, password string) {
	fail := func(state, msg string) {
		ss.mu.Lock()
		ss.State, ss.Error = state, msg
		ss.mu.Unlock()
		ss.log(msg)
	}
	accts, err := s.M.Accounts()
	if err != nil {
		ss.mu.Lock()
		ss.Code = "no_provider"
		ss.mu.Unlock()
		fail("error", err.Error())
		return
	}
	// browsing: a saved file list will do; downloads, previews and checks fetch the rest (fullindex.go)
	ix, err := share.LoadShare(ss.Link, share.LoadOpts{Accounts: accts.All(), Password: password, IndexDir: s.M.IndexDir(), Log: ss.log, ListOK: true, Stop: ss.gone(),
		Meter: ss.measure()})
	ss.measured()
	if err != nil {
		if errors.Is(err, share.ErrPassword) {
			fail("password", err.Error())
		} else {
			fail("error", err.Error())
		}
		return
	}
	s.M.PinIndex(ix.Path)
	if err := ix.EnsureTree(ss.log); err != nil {
		s.M.UnpinIndex(ix.Path)
		ix.Close()
		fail("error", err.Error())
		return
	}
	sum, err := ix.Summary()
	if err != nil {
		s.M.UnpinIndex(ix.Path)
		ix.Close()
		fail("error", err.Error())
		return
	}
	name := sum.Name
	if name == "" {
		name = ss.Title
	}
	if name == "" {
		name = ss.Link[:min(24, len(ss.Link))]
	}
	info := s.M.Store.ShareInfo(ss.Link)
	if info == nil {
		info = map[string]any{}
	}
	info["name"], info["size"], info["files"], info["opened_at"] = name, sum.Size, sum.Files, float64(time.Now().UnixNano())/1e9
	s.saveInside(ix, info) // its systems, games and packed-file count (games.go), once per index
	for _, k := range []string{"format", "version", "access", "created_at", "signature", "owner_fingerprint"} {
		info[k] = ix.Info[k]
	}
	_ = s.M.Store.SetShareInfo(ss.Link, info)
	// a share without a recent availability check gets one now, so the catalog's Health fills
	// in for every share you open (marked as checking in the same step it becomes ready)
	autoCheck := false
	if ix.HasPool && needsCheck(info) {
		if _, err := s.M.Accounts(); err == nil {
			autoCheck = true
		}
	}
	// closed while it loaded (Stop on the share page, or idle): closeSession had no index
	// to let go of then, so it's let go of here, or it would stay open and pinned
	s.smu.Lock()
	live := s.sessions[ss.ID] == ss
	if live {
		ss.mu.Lock()
		ss.Index, ss.Check, ss.State = ix, info["check"], "ready"
		if autoCheck {
			autoCheck = !ss.Checking
			ss.Checking = true
		}
		if ss.Title == "" {
			ss.Title = name
		}
		ss.mu.Unlock()
	}
	s.smu.Unlock()
	if !live {
		s.M.UnpinIndex(ix.Path)
		ix.Close()
		app.ReleaseMemory()
		s.M.TidyIndexCache()
		return
	}
	ss.log(fmt.Sprintf("ready: %s files, %.2f GB", commas(sum.Files), float64(sum.Size)/1e9))
	s.warmParts(ix, info) // Pick systems, ready by the time it's asked for
	if autoCheck {
		ss.log("checking availability: a sample of its articles")
		go s.runCheck(ss, ix, 64)
	}
	app.ReleaseMemory() // building the index and its folder tree can peak at GBs: give it back now
}

func commas(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// memoryReport: the process's memory (app.MemoryInfo) and the shares open in the browser.
func (s *Server) memoryReport() map[string]any {
	out := app.MemoryInfo()
	open := []map[string]any{}
	s.smu.Lock()
	for _, ss := range s.sessions {
		ss.mu.Lock()
		o := map[string]any{"title": ss.Title, "state": ss.State, "idle_s": int(time.Since(ss.LastUsed).Seconds())}
		if ss.Index != nil {
			o["files"], o["pool_entries"] = ss.Index.FileCount, ss.Index.PoolCount
		}
		ss.mu.Unlock()
		open = append(open, o)
	}
	s.smu.Unlock()
	out["open_shares"] = open
	return out
}

func (s *Server) closeSession(ss *session) { // s.smu held
	delete(s.sessions, ss.ID)
	if ss.closed != nil {
		ss.once.Do(func() { close(ss.closed) })
	}
	ss.mu.Lock()
	ix := ss.Index
	ss.Index = nil
	ss.mu.Unlock()
	if ix != nil {
		s.M.UnpinIndex(ix.Path)
		ix.Close()
		app.ReleaseMemory()
		s.M.TidyIndexCache() // its index is idle now
	}
}

func (s *Server) janitor() {
	for range time.Tick(time.Minute) {
		s.smu.Lock()
		for _, ss := range s.sessions {
			ss.mu.Lock()
			// (not while it loads: closing it gives the index fetch up, and that fetch is saved
			// for next time; it closes once it's ready and still unused)
			idle := time.Since(ss.LastUsed) > idleClose && !ss.Checking && !ss.Fetching && ss.State != "loading"
			ss.mu.Unlock()
			if idle {
				s.closeSession(ss)
			}
		}
		s.smu.Unlock()
	}
}

func (s *Server) session(id string) (*session, error) {
	s.smu.Lock()
	defer s.smu.Unlock()
	ss := s.sessions[id]
	if ss == nil {
		return nil, fail(404, "share is not open (it may have been closed after being idle); open it again", "not_open")
	}
	ss.LastUsed = time.Now()
	return ss, nil
}

func (s *Server) ready(id string) (*session, *share.Index, error) {
	ss, err := s.session(id)
	if err != nil {
		return nil, nil, err
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.State != "ready" || ss.Index == nil {
		return nil, nil, fail(409, "share is "+ss.State, "not_ready")
	}
	return ss, ss.Index, nil
}

func (s *Server) shareJSON(ss *session) map[string]any {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	logs := ss.Log
	if len(logs) > 40 {
		logs = logs[len(logs)-40:]
	}
	out := map[string]any{"id": ss.ID, "link": ss.Link, "title": ss.Title, "state": ss.State, "error": ss.Error, "error_code": ss.Code,
		"log": append([]string{}, logs...), "checking": ss.Checking, "check": ss.Check, "info": nil, "catalog": nil, "index": nil,
		"list_only": ss.Index != nil && !ss.Index.HasPool, "fetching": ss.Fetching, "fetch_error": ss.FetchErr, "progress": progressJSON(ss.meter)}
	if ss.State == "ready" {
		out["info"] = s.M.Store.ShareInfo(ss.Link)
	}
	if ss.Index != nil {
		out["index"] = ss.Index.Info
	}
	if e, ok := s.Cat.ByLink(ss.Link); ok {
		out["catalog"] = map[string]any{"id": app.LinkID(e.Link), "title": e.Title, "variant": e.Variant, "listed": e.Listed,
			"source": e.Source, "info": e.Info, "name": catalog.JobName(e, 90)}
	}
	return out
}

// stream resources, rebuilt when the accounts or the connection cap change.
func (s *Server) streamResources() (*engine.Pool, chan struct{}, error) {
	accts, err := s.M.Accounts()
	if err != nil {
		return nil, nil, err
	}
	n := max(1, s.M.Settings.StreamConnections)
	key := fmt.Sprintf("%d|%s", n, accts.Describe())
	for _, a := range accts.All() {
		key += "|" + a.User + a.Password
	}
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	if key != s.streamKey {
		if s.pool != nil {
			s.pool.Close()
		}
		s.pool, s.sem, s.streamKey = engine.NewPool(accts), make(chan struct{}, n), key
	}
	return s.pool, s.sem, nil
}

func fileJSON(f share.FileEntry) map[string]any {
	p := strings.ReplaceAll(f.Path, "\\", "/")
	name := path.Base(p)
	mt := mime.TypeByExtension(strings.ToLower(path.Ext(name)))
	if i := strings.Index(mt, ";"); i >= 0 {
		mt = mt[:i]
	}
	return map[string]any{"fid": f.FID, "name": name, "path": f.Path, "size": f.Size, "packed": f.Packed(), "segments": f.SegCount, "mime": mt}
}

// ---- routes ----

func (s *Server) routes() {
	s.mux.HandleFunc("GET /{$}", s.static("index.html"))
	s.mux.HandleFunc("GET /static/{name}", func(w http.ResponseWriter, r *http.Request) { s.static(r.PathValue("name"))(w, r) })

	s.api("GET /api/session", func(w http.ResponseWriter, r *http.Request) (any, error) {
		need := s.M.Settings.Web.PasswordHash != ""
		local := isLoopback(r)
		return map[string]any{"version": s.Version, "auth_required": need, "logged_in": (!need && local) || s.sessionOK(r), "remote_blocked": !need && !local,
			"local": local, "tray_notify": s.M.Notify != nil && s.M.Settings.Notify}, nil
	})
	s.api("POST /api/login", func(w http.ResponseWriter, r *http.Request) (any, error) {
		stored := s.M.Settings.Web.PasswordHash
		if stored == "" {
			return map[string]any{"ok": true}, nil
		}
		// anyone who can reach the port can call this: a small body, sent promptly
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Second))
		pw := str(bodyMax(r, 64<<10)["password"])
		if !s.loginTurn() {
			return nil, fail(429, "too many login attempts at once; try again in a moment", "busy")
		}
		defer func() { <-s.loginSlot }()
		if !CheckPassword(pw, stored) {
			time.Sleep(time.Second)
			return nil, fail(401, "wrong password", "bad_password")
		}
		s.setCookie(w)
		return map[string]any{"ok": true}, nil
	})
	s.api("POST /api/logout", func(w http.ResponseWriter, r *http.Request) (any, error) {
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1})
		return map[string]any{"ok": true}, nil
	})
	s.api("GET /api/status", s.status)
	// diagnostics (behind the same login as the rest of /api): memory split into Go's and
	// SQLite's share, what is open, and Go heap profiles for `go tool pprof`
	s.api("GET /api/debug/memory", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.memoryReport(), nil
	})
	s.api("GET /api/system/index-cache", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.M.IndexCacheStats(), nil })
	s.api("POST /api/debug/memory/release", func(w http.ResponseWriter, r *http.Request) (any, error) {
		debug.FreeOSMemory() // what is left after this is in use, not garbage waiting to go
		return s.memoryReport(), nil
	})
	for _, name := range []string{"heap", "allocs", "goroutine"} {
		s.mux.Handle("GET /api/debug/pprof/"+name, pprof.Handler(name))
	}
	s.api("POST /api/system/restart", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if s.Restart == nil {
			return nil, fail(400, "usnfetch can restart itself when it runs in the tray (usnfetch tray)", "no_restart")
		}
		s.M.Log("restart asked for in the web app")
		go func() { time.Sleep(300 * time.Millisecond); s.Restart() }() // answer first
		return map[string]any{"ok": true}, nil
	})
	s.setupRoutes()
	s.api("GET /api/logs", func(w http.ResponseWriter, r *http.Request) (any, error) {
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		seq, lines := s.M.Logs(after)
		return map[string]any{"seq": seq, "lines": lines}, nil
	})

	// catalog
	s.api("GET /api/catalog", s.catalogList)
	// import: preview first (what is new, what would change), then apply; a blank detail
	// never replaces a filled one, and differing details are replaced only when asked
	s.api("POST /api/catalog/import", func(w http.ResponseWriter, r *http.Request) (any, error) {
		b := body(r)
		name, src := str(b["name"]), ""
		if name == "" {
			name = "import" // for the log; links pasted without a name get no source
		} else {
			src = strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
		}
		entries := catalog.ParseText(catalog.DecodeListFile([]byte(str(b["text"]))), "")
		if len(entries) == 0 {
			return nil, fail(400, "no usn:// links found in that text", "no_links")
		}
		same := s.sameAs() // a share already known under another spelling of its link stays one entry (samelink.go)
		for i := range entries {
			entries[i].Link = same(entries[i].Link)
		}
		for i := range entries { // the import's name is the source of links no SOURCE: line names
			if entries[i].Source == "" {
				if _, known := s.Cat.ByLink(entries[i].Link); !known {
					entries[i].Source = src
				}
			}
		}
		preview := b["preview"] == true
		res, err := s.Cat.Merge(entries, app.MergeOptions{Overwrite: b["overwrite"] == true, DryRun: preview})
		if err != nil {
			return nil, err
		}
		if !preview {
			s.M.Log(fmt.Sprintf("catalog import %s: %d link(s), %d new, %d filled in, %d changed, %d left as they were", name, len(entries), res.Added, res.Filled, res.Changed, res.Kept))
			// the imported links nothing is known about get the light link check, so Health
			// fills in without opening each share (needs a provider)
			if _, err := s.M.Accounts(); err == nil {
				infos := s.M.Store.AllShareInfo()
				var unchecked []string
				for _, e := range entries {
					if healthOf(infos[e.Link]) == nil {
						unchecked = append(unchecked, e.Link)
					}
				}
				s.queueLinkCheck(unchecked)
			}
		}
		return map[string]any{"found": len(entries), "added": res.Added, "updated": res.Filled + res.Changed, "filled": res.Filled,
			"changed": res.Changed, "kept": res.Kept, "changes": res.Changes, "preview": preview,
			"undo": !preview && res.Added+res.Filled+res.Changed > 0}, nil
	})
	s.api("POST /api/catalog/remove", func(w http.ResponseWriter, r *http.Request) (any, error) {
		ids := map[string]bool{}
		for _, id := range strList(body(r)["ids"]) {
			ids[id] = true
		}
		links := map[string]bool{}
		for _, e := range s.Cat.Snapshot() {
			if ids[app.LinkID(e.Link)] {
				links[e.Link] = true
			}
		}
		return map[string]any{"removed": len(links)}, s.Cat.Remove(links)
	})
	s.planRoutes()
	s.linkCheckRoutes()
	s.revealRoutes()
	s.searchRoutes()
	s.gameRoutes()
	s.biosRoutes()
	s.resetRoutes()
	s.libraryRoutes()
	s.systemRoutes()

	// shares
	s.api("POST /api/shares/open", func(w http.ResponseWriter, r *http.Request) (any, error) {
		b := body(r)
		link, title := str(b["link"]), ""
		if cid := str(b["catalog_id"]); cid != "" {
			e, ok := s.Cat.ByID(cid)
			if !ok {
				return nil, fail(404, "catalog entry not found", "")
			}
			link, title = e.Link, e.Label()
		}
		if link == "" {
			return nil, fail(400, "pass a link or a catalog_id", "")
		}
		ss, err := s.openShare(link, title, str(b["password"]))
		if err != nil {
			return nil, err
		}
		return s.shareJSON(ss), nil
	})
	s.api("GET /api/shares", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.smu.Lock()
		defer s.smu.Unlock()
		out := []map[string]any{}
		for _, ss := range s.sessions {
			ss.mu.Lock()
			out = append(out, map[string]any{"id": ss.ID, "title": ss.Title, "state": ss.State})
			ss.mu.Unlock()
		}
		return out, nil
	})
	s.api("GET /api/shares/{sid}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		ss, err := s.session(r.PathValue("sid"))
		if err != nil {
			return nil, err
		}
		return s.shareJSON(ss), nil
	})
	s.api("POST /api/shares/{sid}/close", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.smu.Lock()
		if ss := s.sessions[r.PathValue("sid")]; ss != nil {
			s.closeSession(ss)
		}
		s.smu.Unlock()
		return map[string]any{"ok": true}, nil
	})
	s.api("GET /api/shares/{sid}/tree", func(w http.ResponseWriter, r *http.Request) (any, error) {
		ss, ix, err := s.ready(r.PathValue("sid"))
		if err != nil {
			return nil, err
		}
		q := r.URL.Query()
		offset := max(0, num(q.Get("offset"), 0))
		limit := min(10000, max(1, num(q.Get("limit"), 2000)))
		d, folders, files, err := ix.ListDir(q.Get("path"), offset, limit, q.Get("sort"))
		if err != nil {
			return nil, err
		}
		if d == nil {
			return nil, fail(404, fmt.Sprintf("no folder %q in this share", q.Get("path")), "no_folder")
		}
		roots, ls := s.localRoots(ss, ix), listings{}
		fj := make([]map[string]any, 0, len(files))
		for _, f := range files {
			m := fileJSON(f)
			if st := fileState(ls, roots, f.Path, f.Size); st != "" {
				m["local"] = st
			}
			fj = append(fj, m)
		}
		dj := make([]map[string]any, 0, len(folders))
		for _, f := range folders {
			dj = append(dj, s.folderJSON(roots, f.Name, f.Path, f.Size, f.Count))
		}
		out := map[string]any{"path": d.Path, "size": d.Size, "count": d.Count, "folders": dj, "files": fj,
			"file_total": d.NFiles, "offset": offset, "truncated": int64(offset+len(files)) < d.NFiles}
		if offset == 0 {
			out["gallery"] = s.galleryKind(ix, d.Path, folders, files).Kind
		}
		return out, nil
	})
	s.api("POST /api/shares/{sid}/check", func(w http.ResponseWriter, r *http.Request) (any, error) {
		ss, ix, err := s.ready(r.PathValue("sid"))
		if err != nil {
			return nil, err
		}
		if err := s.needFull(ss); err != nil {
			return nil, err
		}
		s.startCheck(ss, ix, min(4096, max(8, num(body(r)["sample"], 64))))
		return s.shareJSON(ss), nil
	})
	// a share opened from its saved file list: fetch the rest of its index now
	s.api("POST /api/shares/{sid}/fetch", func(w http.ResponseWriter, r *http.Request) (any, error) {
		ss, _, err := s.ready(r.PathValue("sid"))
		if err != nil {
			return nil, err
		}
		s.fetchFull(ss)
		return s.shareJSON(ss), nil
	})
	// gives up fetching the rest of the index; what was fetched so far isn't kept
	s.api("POST /api/shares/{sid}/fetch/stop", func(w http.ResponseWriter, r *http.Request) (any, error) {
		ss, err := s.session(r.PathValue("sid"))
		if err != nil {
			return nil, err
		}
		ss.mu.Lock()
		halt := ss.stopFet
		if !ss.Fetching {
			halt = nil
		}
		ss.mu.Unlock()
		if halt != nil {
			halt()
		}
		return s.shareJSON(ss), nil
	})
	s.api("POST /api/shares/{sid}/download", s.shareDownload)
	s.api("POST /api/shares/{sid}/plan", s.sharePlan)
	s.api("POST /api/shares/{sid}/ondisk", s.shareOnDisk)
	s.api("GET /api/shares/{sid}/gallery", s.shareGallery)
	s.api("POST /api/queue/pause", func(w http.ResponseWriter, r *http.Request) (any, error) {
		m, _ := body(r)["minutes"].(float64)
		s.M.PauseDownloads(m)
		return s.M.Throttle(), nil
	})
	s.api("POST /api/queue/resume", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.M.ResumeDownloads()
		return s.M.Throttle(), nil
	})
	s.api("POST /api/jobs/reorder", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.M.Reorder(strList(body(r)["ids"]))
		return map[string]any{"ok": true}, nil
	})
	s.api("GET /api/shares/{sid}/search", s.shareSearch)
	s.mux.HandleFunc("GET /api/shares/{sid}/file/{fid}", s.shareFile)

	// jobs
	s.api("GET /api/jobs", func(w http.ResponseWriter, r *http.Request) (any, error) {
		h := s.M.History()
		failed, completed := 0, 0 // over all of History, not just the rows sent
		for _, j := range h {
			switch j.State {
			case "failed":
				failed++
			case "completed":
				completed++
			}
		}
		return map[string]any{"queue": s.M.Queue(), "history": h[:min(300, len(h))], "throttle": s.M.Throttle(),
			"failed": failed, "completed": completed}, nil
	})
	s.api("POST /api/jobs/retry-failed", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"n": s.M.RetryFailed()}, nil
	})
	s.api("POST /api/jobs/clear-completed", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"n": s.M.ClearCompleted()}, nil
	})
	s.api("GET /api/jobs/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		j := s.M.Get(r.PathValue("id"))
		if j == nil {
			return nil, fail(404, "no such job", "")
		}
		return j.View(true), nil
	})
	s.api("POST /api/jobs/{id}/stop", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"ok": s.M.Stop(r.PathValue("id"))}, nil
	})
	s.api("POST /api/jobs/{id}/resume", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"ok": s.M.Resume(r.PathValue("id"), body(r)["redownload"] == true)}, nil
	})
	s.api("DELETE /api/jobs/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"ok": s.M.Delete(r.PathValue("id"), r.URL.Query().Get("files") == "1")}, nil
	})

	// settings
	s.api("GET /api/settings", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.settingsView(), nil })
	s.api("PUT /api/settings", s.settingsPut)
	s.api("POST /api/settings/test-account", func(w http.ResponseWriter, r *http.Request) (any, error) {
		// a saved password is only filled in for the server it was saved for (MergeAccounts)
		accts := s.M.MergeAccounts([]map[string]any{body(r)})
		if len(accts) == 0 {
			return nil, fail(400, "server is required", "")
		}
		a := app.AccountFrom(accts[0])
		t0 := time.Now()
		c, err := nntp.Dial(a, 15*time.Second)
		if err != nil {
			return map[string]any{"ok": false, "message": err.Error()}, nil
		}
		c.Close()
		return map[string]any{"ok": true, "message": fmt.Sprintf("connected and logged in to %s:%d in %d ms", a.Server, a.Port, time.Since(t0).Milliseconds())}, nil
	})
	s.api("POST /api/settings/import-sab", func(w http.ResponseWriter, r *http.Request) (any, error) {
		p := str(body(r)["path"])
		if p == "" {
			p = app.SabIniDefault()
		}
		if st, err := os.Stat(p); p == "" || err != nil || st.IsDir() {
			return nil, fail(400, "sabnzbd.ini not found; give its path (SABnzbd: Config → General shows the config file)", "no_ini")
		}
		found, err := app.ImportSabServers(p)
		if err != nil {
			return nil, err
		}
		st := s.M.Settings
		have := map[string]bool{}
		key := func(a app.AccountSetting) string {
			return strings.ToLower(a.Server) + "|" + strconv.Itoa(a.Port) + "|" + strings.ToLower(a.Username)
		}
		for _, a := range st.Accounts {
			have[key(a)] = true
		}
		added := 0
		for _, a := range found {
			if !have[key(a)] {
				st.Accounts = append(st.Accounts, a)
				added++
			}
		}
		if err := s.M.SaveSettings(); err != nil {
			return nil, err
		}
		if added > 0 {
			s.checkUncheckedLinks()
		}
		return map[string]any{"found": len(found), "added": added, "settings": s.settingsView()}, nil
	})
	s.api("POST /api/settings/web-password", func(w http.ResponseWriter, r *http.Request) (any, error) {
		b := body(r)
		web := &s.M.Settings.Web
		if web.PasswordHash != "" && !CheckPassword(str(b["current"]), web.PasswordHash) {
			return nil, fail(403, "current password is wrong", "bad_password")
		}
		nw := str(b["new"])
		if nw != "" && len(nw) < 8 {
			return nil, fail(400, "use at least 8 characters", "weak")
		}
		if nw == "" && !isLoopback(r) {
			return nil, fail(403, "the password can only be removed from the machine running usnfetch", "remote")
		}
		web.PasswordHash = ""
		if nw != "" {
			web.PasswordHash = HashPassword(nw)
		}
		// a new key for the sessions: every other browser logged in with the old password (or a
		// cookie taken from one) logs in again; this one gets a new cookie below
		web.Secret = app.RandomID(32)
		if err := s.M.SaveSettings(); err != nil {
			return nil, err
		}
		if nw != "" {
			s.setCookie(w)
		}
		return map[string]any{"ok": true, "has_password": nw != ""}, nil
	})
}

func (s *Server) static(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := path.Base(name)
		if strings.ContainsAny(name, `\/:`) || name == ".." || name == "." { // one file of the UI's own, never a path (..\ on Windows)
			http.NotFound(w, r)
			return
		}
		var data []byte
		var err error
		if s.DevDir != "" {
			data, err = os.ReadFile(filepath.Join(s.DevDir, name))
		} else {
			data, err = fs.ReadFile(s.Static, name)
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	}
}

// dataFolder: the data folder, what chose it and what the help about it needs to say (the
// program's own name, usnfetch.exe on Windows only; the usual folder; whether the share
// indexes are kept somewhere else).
func (s *Server) dataFolder() map[string]any {
	prog := "usnfetch"
	if exe, err := os.Executable(); err == nil {
		prog = filepath.Base(exe)
	}
	return map[string]any{"data_dir": s.M.DataDir, "data_from": s.DataFrom, "data_usual": s.DataUsual, "program": prog,
		"index_elsewhere": s.M.Settings.IndexDir != ""}
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) (any, error) {
	q := s.M.Queue()
	accounts := ""
	if a, err := s.M.Accounts(); err == nil {
		accounts = a.Describe()
	}
	running, paused, speed := 0, 0, 0.0
	for _, j := range q {
		if j.State == "planning" || j.State == "downloading" || j.State == "extracting" || j.State == "stopping" {
			running++
		}
		if j.State == "paused" {
			paused++
		}
		speed += j.Rate
	}
	dir := s.M.Settings.CompleteDir
	disk := map[string]any{"path": dir, "free": nil, "total": nil}
	if f, err := app.DiskFree(dir); err == nil {
		disk["free"] = f
	}
	if t, err := app.DiskTotal(dir); err == nil {
		disk["total"] = t
	}
	s.smu.Lock()
	open := len(s.sessions)
	sessions := make([]*session, 0, open)
	for _, ss := range s.sessions {
		sessions = append(sessions, ss)
	}
	s.smu.Unlock()
	sort.Slice(sessions, func(a, b int) bool { return sessions[a].ID < sessions[b].ID }) // the same order each time: the bar shows the first
	// shares whose index is being fetched (opening one, or the rest of one): the status bar
	// shows them like a download, and their speed counts
	opening := []map[string]any{}
	for _, ss := range sessions {
		ss.mu.Lock()
		p, title, rest := progressJSON(ss.meter), ss.Title, ss.Fetching
		ss.mu.Unlock()
		if p != nil {
			speed += float64(p["rate"].(int64))
			opening = append(opening, map[string]any{"id": ss.ID, "title": title, "rest": rest, "done": p["done"], "total": p["total"], "rate": p["rate"], "saving": p["saving"]})
		}
	}
	// the transfer in progress, for the status bar: running jobs first, then the waiting ones
	transfer := []map[string]any{}
	for _, pass := range []bool{true, false} {
		for _, j := range q {
			isRunning := j.State == "planning" || j.State == "downloading" || j.State == "extracting" || j.State == "stopping"
			if isRunning != pass || len(transfer) >= 4 {
				continue
			}
			transfer = append(transfer, map[string]any{"id": j.JobID, "name": j.Name, "picked": j.Picked, "state": j.State, "phase": j.Phase, "bytes": j.Bytes,
				"size": j.Size, "rate": j.Rate, "eta": j.ETA, "file_pos": j.FilePos, "current": j.Current, "missing": j.Missing, "detail": j.Detail,
				"index": j.Index})
		}
	}
	// the jobs that finished last, so the browser can say when one is done or failed, and
	// how many failed in all: every page says so until Activity has been looked at
	recent := []map[string]any{}
	failed, failedAt := 0, 0.0
	for _, j := range s.M.History() {
		if j.State == "failed" {
			failed++
			if j.Finished != nil {
				failedAt = max(failedAt, *j.Finished)
			}
		}
		if len(recent) >= 6 || j.Finished == nil {
			continue
		}
		recent = append(recent, map[string]any{"id": j.JobID, "name": j.Name, "picked": j.Picked, "state": j.State, "detail": j.Detail,
			"finished": *j.Finished, "share": app.LinkID(j.Link)})
	}
	return map[string]any{"version": s.Version, "accounts": accounts, "needs_setup": accounts == "", "disk": disk, "active": len(q), "throttle": s.M.Throttle(), "setup_done": s.M.Settings.SetupDone,
		"transfer": transfer, "can_restart": s.Restart != nil, "recent": recent, "failed": failed, "failed_at": failedAt,
		"running": running, "paused": paused, "speed": speed, "open_shares": open, "opening": opening, "runtime": runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH,
		"python": runtime.Version(), "data_dir": s.M.DataDir, "index_where": s.M.IndexDir(), "index_elsewhere": s.M.Settings.IndexDir != ""}, nil
}

// cover is how much of a share its jobs have downloaded between them.
type cover struct {
	ids   []string
	dirs  []string // the download folders they used (not a library's)
	of    int      // the share's files, as its last planned job counted them
	whole bool     // a download of the whole share completed
}

func (s *Server) catalogList(w http.ResponseWriter, r *http.Request) (any, error) {
	jobs := map[string]app.JobView{}
	covers := map[string]*cover{}
	h, q := s.M.History(), s.M.Queue()
	for i := len(h) - 1; i >= 0; i-- { // oldest first, active last: newest wins
		jobs[h[i].Link] = h[i]
	}
	for _, j := range q {
		jobs[j.Link] = j
	}
	for _, j := range append(append([]app.JobView{}, h...), q...) {
		c := covers[j.Link]
		if c == nil {
			c = &cover{}
			covers[j.Link] = c
		}
		c.ids = append(c.ids, j.JobID)
		if j.Library == "" && j.OutDir != "" {
			c.dirs = append(c.dirs, j.OutDir)
		}
		if j.FileCount != nil && *j.FileCount > c.of {
			c.of = *j.FileCount
		}
		if j.State == "completed" && j.Selected == nil {
			c.whole = true
		}
	}
	infos := s.M.Store.AllShareInfo()
	// how much of a share is on disk: what its jobs finished, or what its download folder holds
	// (more, when a job was deleted and its files kept, or the files were put there by hand)
	got := func(e catalog.Entry) any {
		c := covers[e.Link]
		if c == nil {
			c = &cover{}
		}
		var files int64
		if len(c.ids) > 0 {
			files = s.M.Store.DoneDistinct(c.ids)
		}
		of := int64(c.of)
		if n := int64(num(infos[e.Link]["files"], 0)); n > of { // the share's own count, once opened
			of = n
		}
		more := false
		if s.M.Settings.CompleteDir != "" {
			for _, d := range append(c.dirs, app.JobOutDir(s.M.Settings, catalog.JobName(e, 90))) {
				if !isDir(d) {
					continue
				}
				if n, whole, _ := s.tallies.count(d); n > files {
					files, more = n, !whole
				}
			}
		}
		if files == 0 && !c.whole {
			return nil
		}
		complete := c.whole || (of > 0 && files >= of)
		g := map[string]any{"files": files, "of": of, "complete": complete}
		if more && !complete { // the count ran out of time: at least that many
			g["more"] = true
		}
		return g
	}
	entries := s.Cat.Snapshot()
	out := make([]map[string]any, 0, len(entries))
	sources := map[string]bool{}
	cached := cachedFolders(s.M.IndexDir())
	// ?launcher= and ?device= (a device or a device group; "none": the entries naming none)
	wantL, wantD := strings.TrimSpace(r.URL.Query().Get("launcher")), strings.TrimSpace(r.URL.Query().Get("device"))
	nLaunchers, nDevices := map[string]int{}, map[string]int{}
	for _, e := range entries {
		if e.Source != "" {
			sources[e.Source] = true
		}
		var extra []string
		if name, ok := infos[e.Link]["name"].(string); ok && name != "" {
			extra = append(extra, name) // the opened share's own name
		}
		launchers, devices := catalog.Tags(e, extra...)
		for _, l := range launchers {
			nLaunchers[l]++
		}
		for _, d := range devices {
			nDevices[d]++
		}
		if !tagWanted(wantL, launchers, nil) || !tagWanted(wantD, devices, catalog.DeviceGroup) {
			continue
		}
		var jv, sh, health any
		if j, ok := jobs[e.Link]; ok {
			jv = map[string]any{"id": j.JobID, "state": j.State, "bytes": j.Bytes, "size": j.Size, "rate": j.Rate, "picked": j.Picked, "detail": j.Detail}
		}
		if info := infos[e.Link]; info != nil {
			if info["size"] != nil {
				sh = map[string]any{"name": info["name"], "size": info["size"], "files": info["files"], "packed": info["packed"], "format": info["format"], "access": info["access"]}
			}
			health = healthOf(info)
		}
		openedAt := infos[e.Link]["opened_at"] // when it was last opened to browse (nil: never)
		isCached := false                      // its index is on disk, so it opens in seconds
		if l, err := share.ParseLink(e.Link); err == nil {
			isCached = cached[strings.ToLower(l.FolderID)]
		}
		also := e.Also
		if also == nil {
			also = []string{}
		}
		out = append(out, map[string]any{"id": app.LinkID(e.Link), "link": e.Link, "title": e.Title, "variant": e.Variant, "listed": e.Listed,
			"listed_size": e.Size, "source": e.Source, "sku": e.SKU, "info": e.Info, "also": also, "added": e.Added,
			"name": catalog.JobName(e, 90), "job": jv, "share": sh, "health": health, "got": got(e),
			"launchers": launchers, "devices": devices, "opened_at": openedAt, "cached": isCached, "inside": infos[e.Link]["inside"]})
	}
	type tagCount struct {
		Name  string `json:"name"`
		Group string `json:"group,omitempty"`
		Count int    `json:"count"`
	}
	tl, td := []tagCount{}, []tagCount{}
	for name, n := range nLaunchers {
		tl = append(tl, tagCount{Name: name, Count: n})
	}
	sort.Slice(tl, func(i, j int) bool { return strings.ToLower(tl[i].Name) < strings.ToLower(tl[j].Name) })
	for _, g := range catalog.DeviceGroups {
		for _, name := range catalog.DeviceNames {
			if n := nDevices[name]; n > 0 && catalog.DeviceGroup(name) == g {
				td = append(td, tagCount{Name: name, Group: g, Count: n})
			}
		}
	}
	srcs := []string{}
	for k := range sources {
		srcs = append(srcs, k)
	}
	sort.Strings(srcs)
	return map[string]any{"entries": out, "sources": srcs,
		"tags": map[string]any{"launchers": tl, "devices": td, "groups": catalog.DeviceGroups}, "link_check": s.linkCheckState()}, nil
}

// cachedFolders: the share folders whose index is in the cache folder now. Index files are
// named <folder id>-<manifest hash>.usnindex; a build in progress has a longer name.
func cachedFolders(dir string) map[string]bool {
	out := map[string]bool{}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		name, ok := strings.CutSuffix(e.Name(), ".usnindex")
		if !ok || strings.Contains(name, ".usnindex") {
			continue
		}
		if i := strings.LastIndex(name, "-"); i > 0 {
			out[strings.ToLower(name[:i])] = true
		}
	}
	return out
}

// tagWanted: whether tags pass a ?launcher= / ?device= filter: none given, "none" (no tags),
// one of the tags, or (devices) the group of one of them; letter case is ignored.
func tagWanted(want string, tags []string, group func(string) string) bool {
	switch {
	case want == "":
		return true
	case strings.EqualFold(want, "none"):
		return len(tags) == 0
	}
	for _, t := range tags {
		if strings.EqualFold(t, want) || (group != nil && strings.EqualFold(group(t), want)) {
			return true
		}
	}
	return false
}

// selection is a resolved choice of files and folders of a share.
type selection struct {
	sel     []string         // the job's file selection (nil = the whole share)
	folders []string         // selected folders, outermost only ("" = the whole share)
	exact   []string         // selected files not inside a selected folder
	sizes   map[string]int64 // exact's sizes, when they're known (a pick of systems)
	order   [][]string       // what goes first, tier by tier (app.Job.Order): a pick's systems' games, then what goes with them
	count   int64
	size    int64
	label   string // what was picked, in words ("" = say it from the files and folders)
}

// resolveSel: what a request picked of a share: files and folders ("paths", "folders"), or
// systems and emulators ("systems", "emulators": systems.go).
func (s *Server) resolveSel(ix *share.Index, b map[string]any) (*selection, error) {
	if _, ok := b["systems"]; ok {
		return pickSystems(ix, s.shareReader(ix), strList(b["systems"]), strList(b["emulators"]), strList(b["extras"]), b["no_games"] == true)
	}
	sum, err := ix.Summary()
	if err != nil {
		return nil, err
	}
	out := &selection{count: sum.Files, size: sum.Size, folders: []string{""}}
	paths := map[string]bool{}
	for _, p := range strList(b["paths"]) {
		paths[p] = true
	}
	folders := map[string]bool{}
	for _, f := range strList(b["folders"]) {
		folders[strings.Join(strings.FieldsFunc(strings.ReplaceAll(f, "\\", "/"), func(r rune) bool { return r == '/' }), "/")] = true
	}
	if folders[""] || (len(paths) == 0 && len(folders) == 0) { // the root folder = everything
		return out, nil
	}
	var dirs []*share.DirInfo
	for f := range folders {
		if d, _ := ix.Dir(f); d != nil {
			dirs = append(dirs, d)
		}
	}
	// a folder is selected as "folder/" (everything under it): one entry however many files
	out.folders, out.count, out.size = nil, 0, 0
	var prefixes []string
	for _, d := range dirs {
		nested := false
		for _, o := range dirs {
			if o != d && strings.HasPrefix(d.Path, o.Path+"/") {
				nested = true
			}
		}
		if !nested {
			prefixes = append(prefixes, d.Path+"/")
			out.folders = append(out.folders, d.Path)
			out.count += d.Count
			out.size += d.Size
		}
	}
	for p := range paths {
		under := false
		for _, pre := range prefixes {
			if strings.HasPrefix(strings.ReplaceAll(p, "\\", "/"), pre) {
				under = true
			}
		}
		if fe, _ := ix.FileByPath(p); fe != nil && !under {
			out.exact = append(out.exact, p)
			out.size += fe.Size
		}
	}
	sort.Strings(out.exact)
	sort.Strings(prefixes)
	sort.Strings(out.folders)
	out.sel = append(append([]string{}, out.exact...), prefixes...)
	out.count += int64(len(out.exact))
	if out.count == 0 {
		return nil, fail(400, "nothing selected", "empty")
	}
	return out, nil
}

// jobNameFor: the name a download of this share gets unless one is given.
func (s *Server) jobNameFor(ss *session, name string) string {
	if name != "" {
		return name
	}
	if e, ok := s.Cat.ByLink(ss.Link); ok {
		return catalog.JobName(e, 90)
	}
	return ""
}

// sharePlan previews a download: size against free space, where the files land, and
// what the extractor would do with the archives in it.
func (s *Server) sharePlan(w http.ResponseWriter, r *http.Request) (any, error) {
	ss, ix, err := s.ready(r.PathValue("sid"))
	if err != nil {
		return nil, err
	}
	b := body(r)
	sel, err := s.picked(ix, b)
	if err != nil {
		return nil, err
	}
	st := s.M.Settings
	// one copy per game: offered when the selection takes whole system folders (oneper.go)
	sysIn, _ := systemsIn(ix, sel)
	var one any
	if b["one_per_game"] == true && len(sysIn) > 0 {
		n, games, left, err := s.pickedOnePerGame(ix, b, sel)
		if err != nil {
			return nil, err
		}
		sel, one = n, map[string]any{"games": games, "left_out": left}
	}
	var install any
	if id := str(b["library"]); id != "" {
		lib, ok := st.LibraryByID(id)
		if !ok {
			return nil, fail(404, "no such library", "no_library")
		}
		p, err := s.planInstall(r.Context(), ix, sel, lib)
		if err != nil {
			return nil, err
		}
		install = p.view(lib)
	}
	name, nameAuto, top := s.destination(ss, ix, strings.TrimSpace(str(b["name"])))
	outDir := app.JobOutDir(st, name)
	// where one of its files lands: a picked system's games (not a folder no one looks in)
	var example string
	folderEx := func(p string) string {
		return app.SafeRelPath(app.StripTop(strings.TrimSuffix(p, "/"), top)) + string(os.PathSeparator) + "…"
	}
	for _, p := range sel.folders {
		if p != "" && !share.Hidden(path.Base(p)) && example == "" {
			example = folderEx(p)
		}
	}
	switch {
	case len(sel.order) > 0 && len(sel.order[0]) > 0 && strings.HasSuffix(sel.order[0][0], "/"):
		example = folderEx(sel.order[0][0])
	case len(sel.order) > 0 && len(sel.order[0]) > 0:
		example = app.SafeRelPath(app.StripTop(sel.order[0][0], top))
	case example == "" && len(sel.exact) > 0:
		example = app.SafeRelPath(app.StripTop(sel.exact[0], top))
	}
	free, total := diskSpace(st.CompleteDir)
	// archives: classify the volume-like names per folder, as the extractor will (it reads
	// every file name of the share: kept a while, for one copy per game turned off and on)
	key := selKey(ix, b)
	if one != nil {
		key += fmt.Sprintf(" one %s %v", strings.Join(st.Regions, ","), st.RegionsOnly)
	}
	v, err := s.sels.remember(key+" archives", func() (any, error) {
		arc, singles, err := archivesIn(r.Context(), ix, sel)
		return []any{arc, singles}, err
	})
	if err != nil {
		return nil, err
	}
	arc, singles := v.([]any)[0].(map[string]int), v.([]any)[1].([]string)
	var active []map[string]any
	for _, j := range s.M.Queue() {
		if j.Link == ss.Link {
			active = append(active, map[string]any{"id": j.JobID, "name": j.Name, "state": j.State})
		}
	}
	return map[string]any{"files": sel.count, "size": sel.size, "free": free, "total": total, "complete_dir": st.CompleteDir, "sep": string(os.PathSeparator),
		"name": name, "name_auto": nameAuto, "out_dir": outDir, "example": example, "top": top,
		"extract_default": st.DefaultExtractMode(), "delete_archives": st.DeleteArchives, "min_free_gb": st.MinFreeGB, "archives": arc, "single_examples": singles,
		"active_jobs": active, "install": install, "libraries": libraryList(st),
		"one_can": len(sysIn) > 0, "one": one, "regions": st.Regions, "regions_only": st.RegionsOnly}, nil
}

// archivesIn: the archives of a selection, by kind ("rar", "split", "single", "empty"), as
// the extractor will see them, and the first few single ones' names.
func archivesIn(ctx context.Context, ix *share.Index, sel *selection) (map[string]int, []string, error) {
	byDir := map[string][]string{}
	sizes := map[string]int64{}
	if len(sel.folders) > 0 {
		an, err := ix.ArchiveNames(ctx, sel.folders)
		if err != nil {
			return nil, nil, err
		}
		for d, rows := range an {
			for _, row := range rows {
				byDir[d] = append(byDir[d], row.Name)
				sizes[d+"/"+row.Name] = row.Size
			}
		}
	}
	for _, p := range sel.exact {
		if !extract.LooksLikeVolume(p) {
			continue
		}
		pp := strings.ReplaceAll(p, "\\", "/")
		d, n := path.Dir(pp), path.Base(pp)
		if d == "." {
			d = ""
		}
		byDir[d] = append(byDir[d], n)
		if fe, _ := ix.FileByPath(p); fe != nil {
			sizes[d+"/"+n] = fe.Size
		}
	}
	arc := map[string]int{"rar": 0, "split": 0, "single": 0, "empty": 0}
	var singles []string
	for d, names := range byDir {
		for _, set := range extract.Sets(names) {
			switch {
			case sizes[d+"/"+set.First] == 0:
				arc["empty"]++
			case set.Standalone:
				arc["single"]++
				if len(singles) < 3 {
					singles = append(singles, set.First)
				}
			case set.Kind == "rar":
				arc["rar"]++
			default:
				arc["split"]++
			}
		}
	}
	sort.Strings(singles)
	return arc, singles, nil
}

// shareSearch: folders and files of an open share matching words, under a folder.
func (s *Server) shareSearch(w http.ResponseWriter, r *http.Request) (any, error) {
	ss, ix, err := s.ready(r.PathValue("sid"))
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	t0 := time.Now()
	limit := min(2000, max(1, num(q.Get("limit"), 300)))
	kind := q.Get("kind") // "" any file; games / bios (games.go); or one of share.FileKinds
	if kind == "games" || kind == "bios" {
		return s.shareKindSearch(ss, ix, kind, q.Get("q"), q.Get("path"), limit), nil
	}
	var exts []string
	if kind != "" {
		if exts = share.FileKinds[kind]; exts == nil {
			return nil, fail(400, "kind must be games, bios, video, picture, music, document or archive", "bad_kind")
		}
	}
	res, err := ix.SearchKind(r.Context(), q.Get("q"), q.Get("path"), limit, q.Get("sort"), exts)
	if err != nil {
		if r.Context().Err() != nil {
			return nil, nil // the browser gave up on it (a newer search replaced it)
		}
		return nil, err
	}
	roots, ls := s.localRoots(ss, ix), listings{}
	files := make([]map[string]any, 0, len(res.Files))
	for _, h := range res.Files {
		fj := fileJSON(h.File)
		fj["folder"] = h.Folder
		if st := fileState(ls, roots, h.File.Path, h.File.Size); st != "" {
			fj["local"] = st
		}
		files = append(files, fj)
	}
	folders := make([]map[string]any, 0, len(res.Folders))
	for _, f := range res.Folders {
		folders = append(folders, s.folderJSON(roots, f.Name, f.Path, f.Size, f.Count))
	}
	return map[string]any{"q": q.Get("q"), "path": q.Get("path"), "kind": kind, "folders": folders, "files": files,
		"folder_matches": res.FolderMatches, "file_matches": res.FileMatches, "ms": time.Since(t0).Milliseconds()}, nil
}

func (s *Server) shareDownload(w http.ResponseWriter, r *http.Request) (any, error) {
	ss, ix, err := s.ready(r.PathValue("sid"))
	if err != nil {
		return nil, err
	}
	b := body(r)
	mode := str(b["extract"])
	if !app.ValidExtractMode(mode) {
		return nil, fail(400, "extract must be off, sets or all", "bad_extract")
	}
	if e := str(b["existing"]); e != "" && e != app.ExistingSkip && e != app.ExistingVerify && e != app.ExistingRedownload {
		return nil, fail(400, "existing must be skip, verify or redownload", "bad_existing")
	}
	sel, err := s.picked(ix, b)
	if err != nil {
		return nil, err
	}
	picked, order := pickedLabel(sel), sel.order
	if l := strings.TrimSpace(str(b["label"])); l != "" && sel.sel != nil { // what was picked, in words ("Final Fantasy VII (PlayStation)")
		picked = string([]rune(l)[:min(120, len([]rune(l)))])
	}
	if b["one_per_game"] == true { // one copy per game (oneper.go)
		if sysIn, _ := systemsIn(ix, sel); len(sysIn) > 0 {
			n, _, _, err := s.pickedOnePerGame(ix, b, sel)
			if err != nil {
				return nil, err
			}
			sel = n
			picked = strings.TrimPrefix(picked+" · one per game", " · ")
		}
	}
	o := app.AddOptions{Name: s.jobNameFor(ss, strings.TrimSpace(str(b["name"]))),
		FileSel: sel.sel, Order: order, ExtractMode: mode, Existing: str(b["existing"]), Picked: picked, Size: sel.size,
		Already: int64(num(b["already"], 0)), AlreadyFiles: num(b["already_files"], 0)} // what the review found there: the job shows the rest
	if id := str(b["library"]); id != "" { // into a library: each file where it goes on the device (library.go)
		lib, ok := s.M.Settings.LibraryByID(id)
		if !ok {
			return nil, fail(404, "no such library", "no_library")
		}
		p, err := s.planInstall(r.Context(), ix, sel, lib)
		if err != nil {
			return nil, err
		}
		if p.Files == 0 {
			return nil, fail(400, "none of this has a place in "+lib.Name+": only games in a system folder and BIOS files go into a library", "nothing_fits")
		}
		if p.Files >= maxInstall {
			return nil, fail(400, "that's too much to put into a library in one go: pick systems or games", "too_many")
		}
		o.Library, o.Dest, o.Meta, o.Size = lib.ID, p.Dest, p.Meta, p.Size
		if o.Picked == "" {
			o.Picked = "into " + lib.Name
		}
	}
	j, err := s.M.AddJob(ss.Link, o)
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": j.ID, "files": sel.count, "size": sel.size, "already": o.Already, "already_files": o.AlreadyFiles}, nil
}

// shareFile streams a file straight from Usenet, honouring one HTTP range (players seek
// with these); nothing is written to disk.
func (s *Server) shareFile(w http.ResponseWriter, r *http.Request) {
	ss, ix, err := s.ready(r.PathValue("sid"))
	if err != nil {
		writeErr(w, err)
		return
	}
	fid, _ := strconv.ParseInt(r.PathValue("fid"), 10, 64)
	fe, err := ix.File(fid)
	if err != nil || fe == nil || !fe.Downloadable() {
		writeErr(w, fail(404, "no such file in this share", ""))
		return
	}
	name := path.Base(strings.ReplaceAll(fe.Path, "\\", "/"))
	ct := fileType(name, r) // guard.go: nothing from a share runs as a page here
	sandboxFile(w.Header(), ct)
	w.Header().Set("Vary", "Sec-Fetch-Dest") // an SVG is a picture in an <img>, text in a tab
	if isImage(fe.Path) && fe.Size <= artMaxFile && r.URL.Query().Get("download") != "1" {
		w.Header().Set("Content-Type", ct)
		if s.serveArt(w, r, ix, *fe, name) {
			return
		}
	}
	if err := s.needFull(ss); err != nil {
		writeErr(w, err)
		return
	}
	pool, sem, err := s.streamResources()
	if err != nil {
		writeErr(w, err)
		return
	}
	rd, err := engine.NewFileReader(ix, *fe, pool, s.cache, sem)
	if err != nil {
		writeErr(w, err)
		return
	}
	size, start, end, status := fe.Size, int64(0), fe.Size, 200
	if rng := r.Header.Get("Range"); strings.HasPrefix(rng, "bytes=") && !strings.Contains(rng, ",") {
		a, b, _ := strings.Cut(rng[6:], "-")
		var e1, e2 error
		if a == "" {
			var n int64
			n, e1 = strconv.ParseInt(b, 10, 64)
			start, end = max(0, size-n), size
		} else {
			start, e1 = strconv.ParseInt(a, 10, 64)
			if b != "" {
				var bb int64
				bb, e2 = strconv.ParseInt(b, 10, 64)
				end = min(bb+1, size)
			}
		}
		if e1 != nil || e2 != nil {
			start, end = 0, size
		} else {
			if start >= size || start >= end {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
				w.WriteHeader(416)
				return
			}
			status = 206
		}
	}
	disp := "inline"
	if r.URL.Query().Get("download") == "1" {
		disp, ct = "attachment", "application/octet-stream" // saved as it is, under its own name
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Accept-Ranges", "bytes")
	h.Set("Cache-Control", "private, max-age=86400") // a file id names fixed content of this share
	h.Set("Content-Length", strconv.FormatInt(end-start, 10))
	h.Set("Content-Disposition", fmt.Sprintf("%s; filename*=UTF-8''%s", disp, url.PathEscape(name)))
	if status == 206 {
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end-1, size))
	}
	w.WriteHeader(status)
	if end-start > 50_000_000 {
		s.M.Log(fmt.Sprintf("stream %s bytes %d-%d/%d", name, start, end-1, size))
	}
	if r.Method == http.MethodHead {
		return
	}
	if err := rd.WriteRange(w, start, end); err != nil && r.Context().Err() == nil {
		s.M.Log(fmt.Sprintf("stream %s: %v", name, err))
	}
}

func (s *Server) settingsView() map[string]any {
	st := s.M.Settings
	b, _ := json.Marshal(st)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	accts := []any{}
	for _, a := range st.Accounts {
		ab, _ := json.Marshal(a)
		var am map[string]any
		_ = json.Unmarshal(ab, &am)
		am["has_password"] = a.Password != ""
		am["password"] = ""
		accts = append(accts, am)
	}
	m["accounts"] = accts
	m["web"] = map[string]any{"host": st.Web.Host, "port": st.Web.Port, "has_password": st.Web.PasswordHash != ""}
	m["sab_ini"] = app.SabIniDefault()
	for k, v := range s.dataFolder() { // shown in Settings (read only: set when usnfetch starts)
		m[k] = v
	}
	sz, ur := extract.FindTools(st.SevenZipPath, st.UnrarPath)
	m["tools"] = map[string]any{"sevenzip": sz, "unrar": ur} // what extraction would use ("" = not found)
	def := app.DefaultSettings()                             // advanced mode shows a setting changed from these
	m["defaults"] = map[string]any{"verify": def.Verify, "missing_retries": def.MissingRetries, "max_parallel_jobs": def.MaxParallelJobs,
		"stream_connections": def.StreamConnections, "index_cache_gb": def.IndexCacheGB, "index_dir": "", "sevenzip_path": "", "unrar_path": ""}
	return m
}

func (s *Server) settingsPut(w http.ResponseWriter, r *http.Request) (any, error) {
	b := body(r)
	st := s.M.Settings
	var libs []app.Library
	if v, ok := b["libraries"]; ok {
		var err error
		if libs, err = libraries(v); err != nil {
			return nil, err
		}
		if !isLoopback(r) { // where games go: only on this machine (guard.go)
			if err := librariesRemote(st.Libraries, libs); err != nil {
				return nil, err
			}
		}
	}
	var regions []string
	if v, ok := b["regions"]; ok {
		for _, x := range strList(v) {
			if x = strings.TrimSpace(x); x != "" && len(regions) < 12 {
				regions = append(regions, x)
			}
		}
		if len(regions) == 0 {
			regions = append([]string{}, app.DefaultRegions...)
		}
	}
	// a new download or index folder has to be one that can be made and written to (setup.go),
	// and chosen on this machine (guard.go)
	for _, k := range []string{"complete_dir", "index_dir"} {
		cur := st.CompleteDir
		if k == "index_dir" {
			cur = st.IndexDir
		}
		v, ok := b[k]
		if p := strings.TrimSpace(str(v)); !ok || sameFolder(p, cur) {
			continue
		} else if !isLoopback(r) {
			return nil, folderRemote()
		} else if p != "" {
			if c := folderCheck(p); c["ok"] != true {
				return nil, fail(400, str(c["error"]), "bad_folder")
			}
		} else if k == "complete_dir" {
			return nil, fail(400, "choose a download folder", "bad_folder")
		}
	}
	// the 7-Zip and UnRAR paths pick a program to run: only on this machine, only those (guard.go)
	for k, cur := range map[string]string{"sevenzip_path": st.SevenZipPath, "unrar_path": st.UnrarPath} {
		v, ok := b[k]
		if p := strings.TrimSpace(str(v)); !ok || p == cur {
			continue
		} else if !isLoopback(r) {
			return nil, fail(403, "the 7-Zip and UnRAR paths can only be changed on the machine running usnfetch", "tool_remote")
		} else if p != "" && !toolOK(k, p) {
			what := "7-Zip (7z, 7za or 7zz)"
			if k == "unrar_path" {
				what = "UnRAR (unrar or rar)"
			}
			return nil, fail(400, "that doesn't look like "+what+": give the path of the program itself", "bad_tool")
		}
	}
	getStr := func(k string, dst *string) {
		if v, ok := b[k]; ok {
			*dst = strings.TrimSpace(str(v))
		}
	}
	getInt := func(k string, dst *int) {
		if v, ok := b[k]; ok {
			*dst = num(v, *dst)
		}
	}
	getBool := func(k string, dst *bool) {
		if v, ok := b[k].(bool); ok {
			*dst = v
		}
	}
	getStr("complete_dir", &st.CompleteDir)
	getStr("sevenzip_path", &st.SevenZipPath)
	getStr("unrar_path", &st.UnrarPath)
	getStr("index_dir", &st.IndexDir)
	getInt("missing_retries", &st.MissingRetries)
	getInt("max_parallel_jobs", &st.MaxParallelJobs)
	getInt("stream_connections", &st.StreamConnections)
	getInt("index_cache_gb", &st.IndexCacheGB)
	getInt("min_free_gb", &st.MinFreeGB)
	st.MinFreeGB = min(10000, max(0, st.MinFreeGB))
	getBool("notify", &st.Notify)
	st.IndexCacheGB = min(10000, max(0, st.IndexCacheGB))
	getBool("verify", &st.Verify)
	getBool("extract", &st.Extract)
	getBool("extract_standalone", &st.ExtractStandalone)
	if v, ok := b["speed_limit_mbps"]; ok {
		f, _ := v.(float64)
		if sv, ok := v.(string); ok {
			f, _ = strconv.ParseFloat(strings.TrimSpace(sv), 64)
		}
		st.SpeedLimit = max(0, f)
	}
	if v, ok := b["schedule"]; ok {
		raw, _ := json.Marshal(v)
		var rules []app.ScheduleRule
		if err := json.Unmarshal(raw, &rules); err != nil {
			return nil, fail(400, "schedule: "+err.Error(), "bad_schedule")
		}
		for i, r := range rules {
			if !app.ValidRule(r) {
				return nil, fail(400, fmt.Sprintf("schedule rule %d: times are HH:MM, action is pause or limit (with MB/s)", i+1), "bad_schedule")
			}
		}
		if rules == nil {
			rules = []app.ScheduleRule{}
		}
		st.Schedule = rules
	}
	getBool("delete_archives", &st.DeleteArchives)
	getBool("regions_only", &st.RegionsOnly)
	if libs != nil {
		st.Libraries = libs
	}
	if regions != nil {
		st.Regions = regions
	}
	if v, ok := b["accounts"]; ok {
		var in []map[string]any
		if l, ok := v.([]any); ok {
			for _, x := range l {
				if m, ok := x.(map[string]any); ok {
					in = append(in, m)
				}
			}
		}
		st.Accounts = s.M.MergeAccounts(in)
	}
	if err := s.M.SaveSettings(); err != nil {
		return nil, err
	}
	s.M.Kick()
	if _, ok := b["accounts"]; ok {
		s.checkUncheckedLinks() // a provider was added: the catalog's links can be checked now
	}
	return s.settingsView(), nil
}
