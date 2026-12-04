package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"usnfetch/internal/engine"
	"usnfetch/internal/extract"
	"usnfetch/internal/nntp"
	"usnfetch/internal/share"
)

var (
	activeStates   = map[string]bool{"queued": true, "paused": true, "planning": true, "downloading": true, "extracting": true, "stopping": true}
	runningStates  = map[string]bool{"planning": true, "downloading": true, "extracting": true, "stopping": true}
	finishedStates = map[string]bool{"completed": true, "failed": true, "stopped": true}
)

const filesKeep = 5000 // a job keeps the share's file listing (for choosing files) only up to this many

// FileInfo is one entry of a job's (small) file listing.
type FileInfo struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Segments int64  `json:"segments"`
	Packed   bool   `json:"packed,omitempty"`
}

// Job is one download.
type Job struct {
	ID              string         `json:"job_id"`
	Link            string         `json:"link"`
	Name            string         `json:"name"`
	NameAuto        bool           `json:"name_auto"`
	FileSel         []string       `json:"file_sel"`        // share paths, "dir/" = everything under dir; nil = all
	Order           [][]string     `json:"order,omitempty"` // what goes first, tier by tier (as FileSel names files; tier): a pick's systems' games, then what goes with them
	Password        string         `json:"-"`
	ArchivePassword string         `json:"-"`
	PlanOnly        bool           `json:"plan_only"`
	State           string         `json:"state"`
	Detail          string         `json:"detail"`
	Added           float64        `json:"added"`
	Started         *float64       `json:"started"`
	Finished        *float64       `json:"finished"`
	OutDir          string         `json:"out_dir"`
	Size            int64          `json:"size"`
	Already         int64          `json:"already,omitempty"`       // of Size, what was in its folder before it began (skipped): it shows only the rest
	AlreadyFiles    int            `json:"already_files,omitempty"` // and how many files
	AlreadyKnown    bool           `json:"already_known,omitempty"` // counted by the job itself (before, the review's count)
	Files           []FileInfo     `json:"files"`
	FileCount       int            `json:"file_count"`
	Result          map[string]any `json:"result"`
	IndexFile       string         `json:"index_file"`
	ExtractMode     string         `json:"extract_mode,omitempty"` // "" = the settings' default (see DefaultExtractMode)
	Existing        string         `json:"existing,omitempty"`     // files already on disk: "" skip if the size matches, "verify" (SHA-256), "redownload"
	// Layout "share": files keep the share's folders, minus the share's own single top
	// folder (the job folder stands in for it). "" (jobs from older versions): the top
	// folder common to the selection is dropped, so resumed jobs keep their layout.
	Layout   string   `json:"layout,omitempty"`
	Warnings []string `json:"warnings,omitempty"` // problems that did not fail the job (extraction)
	// Library: the library the job puts its files in ("" = the download folder), and Dest where
	// each one goes in it (share path with / -> full path), worked out when it was queued (web/library.go).
	// FileSel is then exactly Dest's files; nothing is extracted; OutDir is the library's folder.
	Library string            `json:"library,omitempty"`
	Dest    map[string]string `json:"dest,omitempty"`
	Meta    []LibMeta         `json:"meta,omitempty"` // its games' entries for the device's game lists (libmeta.go)
	// Picked says what of the share the job takes ("" = all of it; "Disc 2", "5 items"):
	// jobs of one share share a folder name, so this is what tells them apart.
	Picked string `json:"picked,omitempty"`

	// runtime only
	mu          sync.Mutex
	task        engine.Task
	current     string
	filePos     [2]int
	bytesPrev   int64
	cancel      atomic.Bool
	deleted     bool
	removeFiles bool
	doneCount   int64
	exact       map[string]bool
	prefixes    map[string]bool   // FileSel's folders ("dir/"), for Wants
	tiers       []map[string]bool // Order's files and folders, tier by tier (tier)
	pauseStop   bool              // stopped by a pause: goes back to the queue
	holdStop    bool              // paused on its own: waits in the queue, as "paused", until resumed
	userStop    bool              // stopped with Stop: ends "stopped", whatever paused it before or quits after
	moved       int64             // bytes its finished tasks moved this run (setTask): its speed goes by these
	seen        []byteSample      // what it had moved, as it's looked at while downloading (jobRate)
	meter       *share.Meter      // fetching the share's index (before planning): how far
}

// addBytes: more of the job is done (a file finished, or found already there).
func (j *Job) addBytes(n int64) {
	j.mu.Lock()
	j.bytesPrev += n
	j.mu.Unlock()
}

type byteSample struct {
	t time.Time
	n int64
}

// jobRate: the job's speed, from the bytes it moved in the last 10 seconds across all its
// files. The engine's own speed is per task, and a job of many small files runs a task per
// file, each too short-lived to have one, so the job would read 0 B/s while moving along.
// moved only ever grows (bytes fetched, not the job's total, which jumps when a part-done file
// carries on and drops when a file ends incomplete). taskRate stands in until there's enough
// to go on, and after a gap in the samples (a pause, or nobody looking). j.mu held.
func (j *Job) jobRate(moved int64, taskRate float64) float64 {
	now := time.Now()
	if j.State != "downloading" {
		j.seen = j.seen[:0]
		return taskRate
	}
	if n := len(j.seen); n > 0 && (now.Sub(j.seen[n-1].t) > 5*time.Second || moved < j.seen[n-1].n) {
		j.seen = j.seen[:0] // samples from before a gap say nothing about now
	}
	bytes := moved
	if n := len(j.seen); n == 0 || now.Sub(j.seen[n-1].t) >= 500*time.Millisecond {
		j.seen = append(j.seen, byteSample{now, bytes})
	}
	for len(j.seen) > 1 && now.Sub(j.seen[1].t) >= 10*time.Second {
		j.seen = j.seen[1:] // keep one sample at least 10 s old, as the start of the window
	}
	old := j.seen[0]
	dt := now.Sub(old.t).Seconds()
	if dt < 2 {
		return taskRate
	}
	return max(0, float64(bytes-old.n)/dt)
}

// LayoutShare: see Job.Layout.
const LayoutShare = "share"

func now() float64 { return float64(time.Now().UnixNano()) / 1e9 }

func newJob(link, name string) *Job {
	j := &Job{ID: "usnf_" + RandomID(6), Link: strings.TrimSpace(link), Name: name, NameAuto: name == "",
		State: "queued", Added: now(), Layout: LayoutShare}
	if j.Name == "" {
		if l, err := share.ParseLink(j.Link); err == nil {
			j.Name = "USN_" + l.FolderID[:min(12, len(l.FolderID))]
		} else {
			j.Name = "USN_" + RandomID(4)
		}
	}
	return j
}

type persistedJob struct {
	*Job
	Password        string `json:"password"`
	ArchivePassword string `json:"archive_password"`
	DoneCount       int64  `json:"done_count"`
}

func (j *Job) persisted() persistedJob {
	return persistedJob{Job: j, Password: Seal(j.Password), ArchivePassword: Seal(j.ArchivePassword), DoneCount: j.doneCount}
}

func restoreJob(raw []byte) (*Job, error) {
	var j Job
	if err := json.Unmarshal(raw, &j); err != nil {
		// file_sel was a plain string in very old versions
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			return nil, err
		}
		if s, ok := m["file_sel"].(string); ok {
			m["file_sel"] = []string{s}
		}
		b, _ := json.Marshal(m)
		if err := json.Unmarshal(b, &j); err != nil {
			return nil, err
		}
	}
	var sec struct {
		Password        *string `json:"password"`
		ArchivePassword *string `json:"archive_password"`
		NzoID           string  `json:"nzo_id"`
	}
	_ = json.Unmarshal(raw, &sec)
	if sec.Password != nil {
		j.Password = Unseal(*sec.Password)
	}
	if sec.ArchivePassword != nil {
		j.ArchivePassword = Unseal(*sec.ArchivePassword)
	}
	if j.ID == "" {
		j.ID = sec.NzoID
	}
	if j.ID == "" || j.Link == "" {
		return nil, errors.New("job without id or link")
	}
	if runningStates[j.State] {
		j.State, j.Detail = "queued", "resumed after restart"
	}
	return &j, nil
}

// Wants: is this share path part of the job's selection?
func (j *Job) Wants(path string) bool {
	if j.FileSel == nil {
		return true
	}
	if j.exact == nil {
		j.exact, j.prefixes = map[string]bool{}, map[string]bool{}
		for _, s := range j.FileSel {
			if strings.HasSuffix(s, "/") {
				j.prefixes[s] = true
			} else {
				j.exact[s] = true
			}
		}
	}
	if j.exact[path] {
		return true
	}
	p := strings.ReplaceAll(path, "\\", "/")
	if j.exact[p] { // a library job's files are named with / (Job.Dest)
		return true
	}
	// in a selected folder: each folder the file is in, looked up (a pick of systems can
	// have hundreds of folders, and a build millions of files)
	for i := 0; i < len(p); i++ {
		if p[i] == '/' && j.prefixes[p[:i+1]] {
			return true
		}
	}
	return false
}

// tier: which of the job's tiers (Order) a file is in, by its path or a folder it's in;
// len(Order) when none.
func (j *Job) tier(path string) int {
	if j.tiers == nil {
		for _, l := range j.Order {
			m := map[string]bool{}
			for _, x := range l {
				m[x] = true
			}
			j.tiers = append(j.tiers, m)
		}
	}
	p := strings.ReplaceAll(path, "\\", "/")
	for t, m := range j.tiers {
		if m[path] || m[p] {
			return t
		}
		for i := 0; i < len(p); i++ {
			if p[i] == '/' && m[p[:i+1]] {
				return t
			}
		}
	}
	return len(j.Order)
}

// JobView is what the API shows of a job.
type JobView struct {
	Library     string         `json:"library,omitempty"` // into this library (Job.Library)
	JobID       string         `json:"job_id"`
	Link        string         `json:"link"`
	Name        string         `json:"name"`
	NameAuto    bool           `json:"name_auto"`
	State       string         `json:"state"`
	Detail      string         `json:"detail"`
	Added       float64        `json:"added"`
	Started     *float64       `json:"started"`
	Finished    *float64       `json:"finished"`
	OutDir      string         `json:"out_dir"`
	Size        int64          `json:"size"`
	FileCount   *int           `json:"file_count"`
	Selected    *int           `json:"selected"`
	DoneCount   int64          `json:"done_count"`
	PlanOnly    bool           `json:"plan_only"`
	IndexFile   string         `json:"index_file"`
	Current     string         `json:"current"`
	FilePos     [2]int         `json:"file_pos"`
	Phase       string         `json:"phase"`
	Bytes       int64          `json:"bytes"`
	Rate        float64        `json:"rate"`
	ETA         *float64       `json:"eta"`
	Missing     int64          `json:"missing"`
	ConnErrors  int64          `json:"conn_errors"`
	Files       []FileInfo     `json:"files,omitempty"`
	FileSel     []string       `json:"file_sel,omitempty"`
	Result      map[string]any `json:"result,omitempty"`
	ExtractMode string         `json:"extract_mode,omitempty"`
	Warnings    []string       `json:"warnings,omitempty"`
	Picked      string         `json:"picked,omitempty"`
	Index       *IndexProgress `json:"index,omitempty"` // fetching the share's index first: how far
}

// IndexProgress: how far fetching a share's index is: bytes of it of the total, and how fast.
type IndexProgress struct {
	Done   int64 `json:"done"`
	Total  int64 `json:"total"`
	Rate   int64 `json:"rate"`
	Saving bool  `json:"saving,omitempty"` // all of it arrived: the index file is being finished
}

func (j *Job) View(full bool) JobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := JobView{Library: j.Library, JobID: j.ID, Link: j.Link, Name: j.Name, NameAuto: j.NameAuto, State: j.State, Detail: j.Detail,
		Added: j.Added, Started: j.Started, Finished: j.Finished, OutDir: j.OutDir, Size: j.Size, DoneCount: j.doneCount,
		PlanOnly: j.PlanOnly, IndexFile: j.IndexFile, Current: j.current, FilePos: j.filePos, Phase: j.State, Bytes: j.bytesPrev,
		ExtractMode: j.ExtractMode, Warnings: j.Warnings, Picked: j.Picked}
	if j.FileCount > 0 || j.Files != nil {
		n := max(j.FileCount, len(j.Files))
		v.FileCount = &n
	}
	if j.FileSel != nil {
		n := len(j.FileSel)
		v.Selected = &n
	}
	if j.task != nil {
		if st, phase := j.task.Progress(); st != nil {
			v.Bytes = j.bytesPrev + st.Bytes()
			v.Rate = j.jobRate(j.moved+st.Moved(), st.Rate())
			v.Missing, v.ConnErrors, v.Phase = st.Missing.Load(), st.Errors.Load(), phase
			if v.Rate > 0 {
				eta := float64(j.Size-v.Bytes) / v.Rate
				v.ETA = &eta
			}
		}
	} else if j.State == "completed" {
		v.Bytes = j.Size
	} else if j.State == "downloading" { // between two files' tasks: still moving
		v.Rate = j.jobRate(j.moved, 0)
	} else {
		j.seen = j.seen[:0]
	}
	// a pick with one more system shows what it adds, not the whole pick again: the files that
	// were in its folder already are left out of its size, its progress and its file count
	if j.Already > 0 && v.Size > 0 {
		v.Size, v.Bytes = max(0, v.Size-j.Already), max(0, v.Bytes-j.Already)
		if v.ETA != nil && v.Rate > 0 {
			eta := float64(v.Size-v.Bytes) / v.Rate
			v.ETA = &eta
		}
		if v.FilePos[1] > 0 {
			v.FilePos = [2]int{max(0, v.FilePos[0]-j.AlreadyFiles), max(1, v.FilePos[1]-j.AlreadyFiles)}
		}
	}
	if j.meter != nil {
		if done, total, bps := j.meter.Progress(); total > 0 {
			v.Index, v.Rate = &IndexProgress{done, total, bps, j.meter.Saving()}, float64(bps)
		}
	}
	if full {
		v.Files, v.FileSel, v.Result = j.Files, j.FileSel, j.Result
	}
	return v
}

// ---------------------------------------------------------------------------
// manager
// ---------------------------------------------------------------------------

// Manager runs the job queue.
type Manager struct {
	DataDir      string
	SettingsPath string
	Settings     *Settings
	Store        *Store
	mu           sync.Mutex
	jobs         map[string]*Job
	order        []string
	logMu        sync.Mutex
	logLines     []string
	logSeq       int64
	shuttingDown atomic.Bool
	pinned       map[string]int
	lock         *InstanceLock
	stopSched    chan struct{}
	kick         chan struct{}
	paused       atomic.Bool
	throttle     atomic.Pointer[Throttle]
	diskLow      atomic.Pointer[diskLow] // downloads paused for lack of space (throttle.go)
	// Notify shows a notification on this machine (set in tray mode): a download finished or
	// failed, the disk filled up. warn: the warning style.
	Notify  func(title, body string, warn bool)
	indexed func(link string) // OnIndexed
	tidy    tidyRun           // upkeep of the index cache (compress.go)
}

// NewManager opens the data folder (locking it), imports the previous version's files
// once, sweeps the index cache and (start) runs the scheduler.
func NewManager(dataDir string, start bool) (*Manager, error) {
	m := &Manager{DataDir: dataDir, SettingsPath: filepath.Join(dataDir, "usnfetch_gui.json"), jobs: map[string]*Job{},
		pinned: map[string]int{}, stopSched: make(chan struct{}), kick: make(chan struct{}, 1)}
	if start {
		l, err := Lock(filepath.Join(dataDir, "usnfetch_gui_state.json.lock"))
		if err != nil {
			return nil, err
		}
		m.lock = l
	}
	s, err := LoadSettings(m.SettingsPath)
	if err != nil {
		m.lock.Release()
		return nil, err
	}
	m.Settings = s
	if s.Recovered != "" {
		m.Log("settings: " + s.Recovered)
	}
	var reset *ResetOptions // asked for in System → Reset: done now, before anything opens the files
	var resetErr error
	oldIndexDir := m.IndexDir()
	if start {
		if reset = pendingReset(dataDir); reset != nil && reset.Settings {
			resetErr = m.resetSettings(reset.KeepProviders)
		}
	}
	if m.Store, err = OpenStore(filepath.Join(dataDir, "usnfetch.db")); err != nil {
		m.lock.Release()
		return nil, err
	}
	if reset != nil {
		m.applyReset(*reset, resetErr, oldIndexDir, m.IndexDir())
		_ = os.Remove(resetPath(dataDir))
	}
	if err := m.Store.Migrate(dataDir, m.Log); err != nil {
		m.Log("import of the previous version's files failed: " + err.Error())
	}
	jobs, err := m.Store.LoadJobs()
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		m.jobs[j.ID] = j
		m.order = append(m.order, j.ID)
	}
	m.applyThrottle()
	if start {
		go m.governor()
		go m.scheduler()
		m.TidyIndexCache() // convert, cut down, zip and compress what nothing is using
	}
	return m, nil
}

func (m *Manager) Log(msg string) {
	line := time.Now().Format("[15:04:05] ") + msg
	m.logMu.Lock()
	m.logLines = append(m.logLines, line)
	if len(m.logLines) > 2000 {
		m.logLines = m.logLines[len(m.logLines)-2000:]
	}
	m.logSeq++
	m.logMu.Unlock()
	fmt.Fprintln(os.Stderr, line)
}

// Logs returns the current sequence number and the lines after `after`.
func (m *Manager) Logs(after int64) (int64, []string) {
	m.logMu.Lock()
	defer m.logMu.Unlock()
	n := int64(len(m.logLines))
	if after > 0 {
		n = min(max(0, m.logSeq-after), int64(len(m.logLines)))
	} else {
		n = min(n, 500)
	}
	return m.logSeq, append([]string{}, m.logLines[int64(len(m.logLines))-n:]...)
}

func (m *Manager) SaveSettings() error { return SaveSettings(m.Settings, m.SettingsPath) }

func (m *Manager) SaveState() {
	m.mu.Lock()
	jobs := make([]*Job, 0, len(m.order))
	for _, id := range m.order {
		jobs = append(jobs, m.jobs[id])
	}
	m.mu.Unlock()
	if err := m.Store.SaveJobs(jobs); err != nil {
		m.Log("saving job state failed: " + err.Error())
	}
}

func (m *Manager) IndexDir() string {
	if m.Settings.IndexDir != "" {
		return m.Settings.IndexDir
	}
	return filepath.Join(m.DataDir, "index_cache")
}

// Accounts: the enabled accounts, ordered by priority.
func (m *Manager) Accounts() (*engine.AccountSet, error) {
	var accts []*nntp.Account
	for _, a := range m.Settings.Accounts {
		if a.Enabled && strings.TrimSpace(a.Server) != "" {
			accts = append(accts, AccountFrom(a))
		}
	}
	if len(accts) == 0 {
		if len(m.Settings.Accounts) > 0 {
			return nil, errors.New("every Usenet provider is disabled (Settings → Usenet providers)")
		}
		return nil, errors.New("no Usenet provider yet: add one in Settings → Usenet providers")
	}
	return engine.NewAccountSet(accts)
}

func AccountFrom(a AccountSetting) *nntp.Account {
	port := a.Port
	if port == 0 {
		port = 563
	}
	return &nntp.Account{Name: a.Name, Server: strings.TrimSpace(a.Server), Port: port, SSL: a.SSL, User: a.Username,
		Password: a.Password, Connections: max(1, a.Connections), Priority: max(0, a.Priority)}
}

// ---- index cache (upkeep in compress.go) ----

func (m *Manager) PinIndex(path string) {
	m.mu.Lock()
	m.pinned[strings.ToLower(path)]++
	m.mu.Unlock()
}

func (m *Manager) UnpinIndex(path string) {
	m.mu.Lock()
	k := strings.ToLower(path)
	if m.pinned[k] > 1 {
		m.pinned[k]--
	} else {
		delete(m.pinned, k)
	}
	m.mu.Unlock()
}

// OnIndexed: f is told when a job is done with its share's index, which is in the cache. The
// web app works out what's in the share then, so a build that was only downloaded is in
// Search like a browsed one. f runs on the job's goroutine before the job finishes, after
// it has closed the index, so no job of that share has it open meanwhile (they run one at
// a time) and nothing reads it as it changes.
func (m *Manager) OnIndexed(f func(link string)) {
	m.mu.Lock()
	m.indexed = f
	m.mu.Unlock()
}

// dropIndex: the job is done with its index. It stays in the cache (browsing the share, or
// downloading more of it, reuses it), which keeps the most recently used within its limit.
func (m *Manager) dropIndex(j *Job) {
	if j.IndexFile == "" {
		return
	}
	j.IndexFile = ""
	m.TidyIndexCache()
}

// ---- queue operations ----

func (m *Manager) Add(link, name, password, archivePassword string, planOnly bool, fileSel []string) (*Job, error) {
	return m.AddJob(link, AddOptions{Name: name, Password: password, ArchivePassword: archivePassword,
		PlanOnly: planOnly, FileSel: fileSel})
}

// AddOptions for AddJob.
type AddOptions struct {
	Name                      string
	Password, ArchivePassword string
	PlanOnly                  bool
	FileSel                   []string          // nil = the whole share
	Order                     [][]string        // what goes first (Job.Order)
	ExtractMode               string            // "" = the settings' default
	Existing                  string            // "" (skip what's there), ExistingVerify, ExistingRedownload
	Picked                    string            // what of the share this is, for telling jobs apart (see Job.Picked)
	Size                      int64             // the planned size, shown while it waits (0 = not known yet)
	Already                   int64             // of it, what the review found already there (shown less, while it waits)
	AlreadyFiles              int               // and how many files
	Library                   string            // into this library (see Job.Library), with Dest
	Dest                      map[string]string // share path -> where it goes in the library
	Meta                      []LibMeta         // the games' entries for the device's game lists
}

func sameSel(a, b []string) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	x, y := append([]string{}, a...), append([]string{}, b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// AddJob queues a download. The same selection of a share that is already queued or
// running is not queued twice; a different selection of it is a job of its own (the
// scheduler runs one job per share at a time, so they never write the same folder at once).
func (m *Manager) AddJob(link string, o AddOptions) (*Job, error) {
	link = strings.TrimSpace(link)
	if _, err := share.ParseLink(link); err != nil {
		return nil, err
	}
	if !ValidExtractMode(o.ExtractMode) {
		return nil, fmt.Errorf("unknown extract mode %q", o.ExtractMode)
	}
	m.mu.Lock()
	for _, id := range m.order {
		if j := m.jobs[id]; j.Link == link && activeStates[j.State] && j.Library == o.Library && (o.Library != "" || sameSel(j.FileSel, o.FileSel)) && (o.Library == "" || sameDest(j.Dest, o.Dest)) {
			m.mu.Unlock()
			m.Log(fmt.Sprintf("not adding duplicate of %s (%s) for the same link and selection", j.ID, j.State))
			return j, nil
		}
	}
	j := newJob(link, o.Name)
	if o.Existing != "" && o.Existing != ExistingSkip && o.Existing != ExistingVerify && o.Existing != ExistingRedownload {
		m.mu.Unlock()
		return nil, fmt.Errorf("unknown handling %q for files already on disk", o.Existing)
	}
	if o.Existing == ExistingSkip {
		o.Existing = ""
	}
	j.Password, j.ArchivePassword, j.PlanOnly, j.ExtractMode, j.Existing = o.Password, o.ArchivePassword, o.PlanOnly, o.ExtractMode, o.Existing
	j.Picked, j.Size = o.Picked, max(0, o.Size)
	if o.Existing != ExistingRedownload {
		j.Already, j.AlreadyFiles = min(max(0, o.Already), j.Size), max(0, o.AlreadyFiles)
	}
	if o.FileSel != nil {
		j.FileSel = append([]string{}, o.FileSel...)
	}
	j.Order = o.Order
	if o.Library != "" { // into a library: exactly the files it has a place for, as they are
		lib, ok := m.Settings.LibraryByID(o.Library)
		if !ok || len(o.Dest) == 0 {
			m.mu.Unlock()
			return nil, fmt.Errorf("no such library, or nothing that goes in it")
		}
		j.Library, j.Dest, j.Meta, j.OutDir, j.ExtractMode = lib.ID, o.Dest, o.Meta, lib.Path, ExtractOff
		j.FileSel = make([]string, 0, len(o.Dest))
		for p := range o.Dest {
			j.FileSel = append(j.FileSel, p)
		}
		sort.Strings(j.FileSel)
	}
	m.jobs[j.ID] = j
	m.order = append(m.order, j.ID)
	m.mu.Unlock()
	m.SaveState()
	m.Log(fmt.Sprintf("queued %s (%s)", j.Label(), j.ID))
	return j, nil
}

// jobLog is the log for one job's downloads: lines say which job they are about, and
// the progress lines (every couple of seconds from the engine) are kept to one in 30 s.
func (m *Manager) jobLog(j *Job) func(string) {
	var last time.Time
	var mu sync.Mutex
	return func(s string) {
		if progressLine.MatchString(s) {
			mu.Lock()
			skip := time.Since(last) < 30*time.Second
			if !skip {
				last = time.Now()
			}
			mu.Unlock()
			if skip {
				return
			}
		}
		m.Log(j.Label() + ": " + strings.TrimSpace(s))
	}
}

var progressLine = regexp.MustCompile(`^\s*\d+\.\d+%`)

// Label is the job as people see it: its name, and what of the share it takes.
func (j *Job) Label() string {
	if j.Picked != "" {
		return j.Name + " — " + j.Picked
	}
	return j.Name
}

func (m *Manager) Get(id string) *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.jobs[id]
}

func (m *Manager) Stop(id string) bool {
	j := m.Get(id)
	if j == nil {
		return false
	}
	j.mu.Lock()
	defer func() { m.SaveState() }()
	defer j.mu.Unlock()
	switch {
	case runningStates[j.State]:
		j.cancel.Store(true)
		j.userStop, j.pauseStop, j.holdStop = true, false, false // not back to the queue when a pause ends
		if j.task != nil {
			j.task.Stop()
		}
		j.State = "stopping"
		return true
	case j.State == "queued" || j.State == "paused":
		j.State, j.Detail = "stopped", "stopped before start"
		return true
	}
	return false
}

// PauseJob holds one job in the queue: a running one stops (keeping what it has) and
// waits as "paused", like a queued one, until it is resumed.
func (m *Manager) PauseJob(id string) bool {
	j := m.Get(id)
	if j == nil {
		return false
	}
	j.mu.Lock()
	defer func() { m.SaveState() }()
	defer j.mu.Unlock()
	switch {
	case runningStates[j.State] && j.State != "stopping":
		j.holdStop = true
		j.cancel.Store(true)
		if j.task != nil {
			j.task.Stop()
		}
		j.State = "stopping"
		return true
	case j.State == "queued":
		j.State, j.Detail = "paused", "paused"
		return true
	}
	return false
}

func (m *Manager) Resume(id string, redownload bool) bool {
	j := m.Get(id)
	if j != nil && j.State == "paused" {
		j.mu.Lock()
		j.State, j.Detail = "queued", ""
		j.cancel.Store(false)
		j.mu.Unlock()
		m.SaveState()
		return true
	}
	if j == nil || !finishedStates[j.State] {
		return false
	}
	if redownload {
		_ = m.Store.ResetDone(j.ID)
		j.doneCount = 0
	}
	j.mu.Lock()
	j.State, j.Detail, j.PlanOnly = "queued", "", false
	j.cancel.Store(false)
	j.mu.Unlock()
	m.SaveState()
	return true
}

func (m *Manager) SetFiles(id string, paths []string) bool {
	j := m.Get(id)
	if j == nil || runningStates[j.State] {
		return false
	}
	j.mu.Lock()
	j.FileSel, j.exact, j.prefixes = nil, nil, nil
	if paths != nil {
		j.FileSel = append([]string{}, paths...)
	}
	j.mu.Unlock()
	m.SaveState()
	return true
}

func (m *Manager) Delete(id string, removeFiles bool) bool {
	m.mu.Lock()
	j := m.jobs[id]
	if j == nil {
		m.mu.Unlock()
		return false
	}
	delete(m.jobs, id)
	for i, o := range m.order {
		if o == id {
			m.order = append(m.order[:i:i], m.order[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	j.mu.Lock()
	j.deleted = true
	j.cancel.Store(true)
	running := j.task != nil || runningStates[j.State]
	if j.task != nil {
		j.task.Stop()
	}
	j.removeFiles = removeFiles
	j.mu.Unlock()
	if !running {
		if removeFiles && j.OutDir != "" && j.Library == "" { // a library's folder is never deleted
			m.removeDir(j)
		}
		m.dropIndex(j)
	}
	m.SaveState() // also deletes its done records
	return true
}

// RetryFailed puts every failed job back in the queue, keeping what each has done (like
// Resume on each). It returns how many went back.
func (m *Manager) RetryFailed() int {
	m.mu.Lock()
	var failed []*Job
	for _, id := range m.order {
		if j := m.jobs[id]; j != nil {
			failed = append(failed, j)
		}
	}
	m.mu.Unlock()
	n := 0
	for _, j := range failed {
		j.mu.Lock()
		if j.State == "failed" && !j.deleted {
			j.State, j.Detail, j.PlanOnly = "queued", "", false
			j.cancel.Store(false)
			n++
		}
		j.mu.Unlock()
	}
	if n > 0 {
		m.SaveState()
	}
	return n
}

// ClearCompleted takes every completed job out of History, like Delete without its files
// on each, but saves and tidies the index cache once. It returns how many went.
func (m *Manager) ClearCompleted() int {
	m.mu.Lock()
	var gone []*Job
	keep := make([]string, 0, len(m.order))
	for _, id := range m.order {
		j := m.jobs[id]
		if j != nil {
			j.mu.Lock()
			done := j.State == "completed"
			if done {
				j.deleted = true
			}
			j.mu.Unlock()
			if done {
				gone = append(gone, j)
				delete(m.jobs, id)
				continue
			}
		}
		keep = append(keep, id)
	}
	m.order = keep
	m.mu.Unlock()
	if len(gone) == 0 {
		return 0
	}
	tidy := false
	for _, j := range gone {
		if j.IndexFile != "" {
			j.IndexFile, tidy = "", true
		}
	}
	if tidy {
		m.TidyIndexCache()
	}
	m.SaveState() // also deletes their done records
	return len(gone)
}

// inDownloads: a folder inside the download folder (not the folder itself).
func (m *Manager) inDownloads(dir string) bool {
	root, _ := filepath.Abs(m.Settings.CompleteDir)
	d, _ := filepath.Abs(dir)
	prefix := strings.ToLower(root)
	if !strings.HasSuffix(prefix, string(os.PathSeparator)) { // a drive's root (E:\) has its own
		prefix += string(os.PathSeparator)
	}
	return len(d) > len(prefix) && strings.HasPrefix(strings.ToLower(d), prefix)
}

func (m *Manager) removeDir(j *Job) {
	d, _ := filepath.Abs(j.OutDir)
	if !m.inDownloads(d) {
		m.Log("refusing to delete " + d + ": not under the download folder")
		return
	}
	// every download of one share lands in the same folder: while another job still has it
	// (queued, running or in History), its files stay too (j is out of m.jobs by now)
	m.mu.Lock()
	var other *Job
	for _, o := range m.jobs {
		if o == j {
			continue
		}
		o.mu.Lock()
		od := o.OutDir
		o.mu.Unlock()
		if od == "" {
			continue
		}
		if a, _ := filepath.Abs(od); strings.EqualFold(a, d) {
			other = o
			break
		}
	}
	m.mu.Unlock()
	if other != nil {
		m.Log("kept " + d + ": " + other.Label() + " (" + other.ID + ") downloads to it too; delete that job's files to delete the folder")
		return
	}
	_ = os.RemoveAll(d)
	m.Log("deleted " + d)
}

// Shutdown stops running jobs so their checkpoints flush; they re-queue on next start.
func (m *Manager) Shutdown(timeout time.Duration) {
	m.shuttingDown.Store(true)
	close(m.stopSched)
	m.mu.Lock()
	var running []*Job
	for _, j := range m.jobs {
		if runningStates[j.State] {
			running = append(running, j)
		}
	}
	m.mu.Unlock()
	for _, j := range running {
		j.cancel.Store(true)
		j.mu.Lock()
		if j.task != nil {
			j.task.Stop()
		}
		j.mu.Unlock()
	}
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		busy := false
		for _, j := range running {
			if runningStates[j.State] {
				busy = true
			}
		}
		if !busy {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, j := range running { // still winding down when time ran out: saved as what was asked of it
		j.mu.Lock()
		if runningStates[j.State] {
			switch {
			case j.userStop:
				j.State, j.Detail = "stopped", "stopped (resumable)"
			case j.holdStop:
				j.State, j.Detail = "paused", "paused"
			}
		}
		j.mu.Unlock()
	}
	m.SaveState()
	m.Store.Close()
	m.lock.Release()
}

func (m *Manager) Queue() []JobView   { return m.views(true) }
func (m *Manager) History() []JobView { return m.views(false) } // newest first

func (m *Manager) views(active bool) []JobView {
	m.mu.Lock()
	jobs := make([]*Job, 0, len(m.order))
	for _, id := range m.order {
		jobs = append(jobs, m.jobs[id])
	}
	m.mu.Unlock()
	var out []JobView
	if active {
		for _, j := range jobs {
			if activeStates[j.State] {
				out = append(out, j.View(false))
			}
		}
	} else {
		for i := len(jobs) - 1; i >= 0; i-- {
			if finishedStates[jobs[i].State] {
				out = append(out, jobs[i].View(false))
			}
		}
	}
	if out == nil {
		out = []JobView{}
	}
	return out
}

// ---- running jobs ----

func (m *Manager) scheduler() {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-m.stopSched:
			return
		case <-t.C:
		}
		if m.paused.Load() {
			continue
		}
		m.mu.Lock()
		running := 0
		for _, j := range m.jobs {
			if runningStates[j.State] {
				running++
			}
		}
		var next *Job
		if running < max(1, m.Settings.MaxParallelJobs) {
			busy := map[string]bool{} // shares with a running job: their jobs share a folder
			for _, j := range m.jobs {
				if runningStates[j.State] {
					busy[j.Link] = true
				}
			}
			for _, id := range m.order {
				if j := m.jobs[id]; j.State == "queued" && !busy[j.Link] {
					next = j
					break
				}
			}
		}
		if next != nil {
			s := now()
			next.mu.Lock()
			next.State, next.Started, next.Detail, next.bytesPrev, next.current = "planning", &s, "", 0, ""
			next.Warnings = nil
			next.cancel.Store(false)
			next.mu.Unlock()
		}
		m.mu.Unlock()
		if next != nil {
			go m.run(next)
		}
	}
}

func (m *Manager) finish(j *Job, state, detail string) {
	j.mu.Lock()
	if j.cancel.Load() && state != "completed" {
		if j.userStop && !j.deleted {
			if state != "stopped" {
				detail = "stopped (resumable)"
			}
			state = "stopped"
		} else if m.shuttingDown.Load() {
			state, detail = "queued", "resumes on next start"
			if j.holdStop {
				state, detail = "paused", "paused"
			}
		} else if j.holdStop && !j.deleted {
			state, detail = "paused", "paused: carries on from where it was when resumed"
		} else if j.pauseStop && !j.deleted {
			state, detail = "queued", "paused"
		} else if !j.deleted {
			if state != "stopped" {
				detail = "stopped (resumable)"
			}
			state = "stopped"
		}
	}
	t := now()
	j.pauseStop, j.holdStop, j.userStop = false, false, false
	j.State, j.Detail, j.Finished, j.task, j.current = state, detail, &t, nil, ""
	deleted := j.deleted
	j.mu.Unlock()
	if !deleted {
		m.SaveState()
	}
	msg := fmt.Sprintf("%s: %s", j.Label(), state)
	if detail != "" {
		msg += " -- " + detail
	}
	if !deleted {
		switch state {
		case "completed":
			m.notify("Download finished", j.Label(), false)
		case "failed":
			m.notify("Download failed", j.Label()+": "+detail, true)
		}
	}
	msg += " (" + j.ID + ")"
	m.Log(msg)
}

func (m *Manager) run(j *Job) {
	defer func() {
		if r := recover(); r != nil {
			m.Log(fmt.Sprintf("%v\n%s", r, debug.Stack()))
			m.finish(j, "failed", fmt.Sprint(r))
		}
		if j.deleted {
			_ = m.Store.ResetDone(j.ID) // what it finished after it was deleted (the last batch goes in as it stops)
			m.dropIndex(j)
			if j.removeFiles && j.OutDir != "" && j.Library == "" {
				m.removeDir(j)
			}
		}
	}()
	accts, err := m.Accounts()
	if err != nil {
		m.finish(j, "failed", "RuntimeError: "+err.Error())
		return
	}
	meter := &share.Meter{} // a share whose index isn't saved fetches it first: the status bar shows how far
	j.mu.Lock()
	j.meter = meter
	j.mu.Unlock()
	load := &loading{m: m, j: j, stop: make(chan struct{})} // Stop, Delete or quitting gives up fetching the index too
	m.setTask(j, load)
	j.mu.Lock()
	if j.cancel.Load() { // stopped on its way here
		load.Stop()
	}
	j.mu.Unlock()
	ix, err := share.LoadShare(j.Link, share.LoadOpts{Accounts: accts.All(), Password: j.Password, IndexDir: m.IndexDir(), Log: m.Log, Meter: meter, Stop: load.stop})
	m.setTask(j, nil)
	j.mu.Lock()
	j.meter = nil
	j.mu.Unlock()
	if err != nil {
		if errors.Is(err, share.ErrPassword) {
			m.finish(j, "failed", "this share is password protected: set the share password on the job")
		} else {
			m.finish(j, "failed", err.Error())
		}
		return
	}
	j.mu.Lock()
	j.IndexFile = ix.Path
	j.mu.Unlock()
	state, detail := m.download(j, ix, accts)
	ix.Close()
	ReleaseMemory() // a big share's index build or file list: give it back now, not over minutes
	m.mu.Lock()
	f := m.indexed
	m.mu.Unlock()
	if f != nil && !j.deleted && !m.shuttingDown.Load() {
		f(j.Link) // what's in the share, for Search (OnIndexed): before the next job of it can start
	}
	if state == "completed" {
		m.dropIndex(j)
	}
	if lib, ok := m.Settings.LibraryByID(j.Library); ok && (state == "completed" || state == "failed") && !j.deleted && !m.shuttingDown.Load() {
		m.applyLibMeta(j, state == "completed") // the games' entries into the device's game lists (libmeta.go)
		if state == "completed" {
			m.refreshLibrary(lib) // and its front-end reloads them (library.go)
		}
	}
	m.finish(j, state, detail)
}

// safeName: one folder or file name, safe on Windows. Separators go too, so a name from
// a catalog title or a request (`..\..\x`) stays one folder inside the download folder.
func safeName(part string) string {
	part = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 0x20 {
			return '_'
		}
		return r
	}, part)
	part = strings.TrimRight(part, " .")
	if part == "" {
		part = "_"
	}
	base := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
	switch base {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return "_" + part
	}
	return part
}

// SafeRelPath: a share-supplied path as a relative path that cannot leave the job folder.
func SafeRelPath(p string) string {
	var parts []string
	for _, x := range pathSep.Split(p, -1) {
		if x != "" && x != "." && x != ".." {
			parts = append(parts, safeName(x))
		}
	}
	if len(parts) == 0 {
		return "file.bin"
	}
	return filepath.Join(parts...)
}

var pathSep = regexp.MustCompile(`[\\/]+`)

// JobOutDir: where a job's files land: a folder of its own in the download folder.
func JobOutDir(s *Settings, name string) string {
	return filepath.Join(s.CompleteDir, safeName(name))
}

// StripTop drops the folder top (if the share path is inside it) from a share path.
func StripTop(p, top string) string {
	rel := strings.Trim(strings.ReplaceAll(p, "\\", "/"), "/")
	if top != "" && strings.HasPrefix(rel, top+"/") {
		rel = rel[len(top)+1:]
	}
	return rel
}

func commonTop(paths []string) string {
	first := ""
	for i, p := range paths {
		s := pathSep.Split(strings.Trim(p, `/\`), -1)
		if len(s) < 2 {
			return ""
		}
		if i == 0 {
			first = s[0]
		} else if s[0] != first {
			return ""
		}
	}
	return first
}

// topFolder is commonTop worked out one path at a time, without keeping the paths.
type topFolder struct {
	first string
	n     int
	none  bool
}

func (t *topFolder) add(p string) {
	if t.none {
		return
	}
	s := strings.Trim(p, `/\`)
	i := strings.IndexAny(s, `/\`)
	if i < 0 { // a file at the top: no common folder
		t.none = true
		return
	}
	if t.n == 0 {
		t.first = s[:i]
	} else if s[:i] != t.first {
		t.none = true
	}
	t.n++
}

func (t *topFolder) top() string {
	if t.none {
		return ""
	}
	return t.first
}

// loading: a job's task while it opens its share (fetching the index, if it isn't saved).
// Stop, Delete and quitting give the fetch up; a pause lets it finish, since the index is
// saved and the job carries on from it (fetching a big one again would start from nothing).
// Its Stop is called with the job's lock held, as every task's is.
type loading struct {
	m    *Manager
	j    *Job
	stop chan struct{}
	once sync.Once
}

func (l *loading) Stop() {
	if l.j.userStop || l.j.deleted || l.m.shuttingDown.Load() {
		l.once.Do(func() { close(l.stop) })
	}
}

func (l *loading) Progress() (*engine.Stats, string) { return nil, "" }

func (m *Manager) setTask(j *Job, t engine.Task) {
	j.mu.Lock()
	if j.task != nil { // what the task moved counts on for the job's speed
		if st, _ := j.task.Progress(); st != nil {
			j.moved += st.Moved()
		}
	}
	j.task = t
	j.mu.Unlock()
}

// download plans, downloads + verifies the selected files and extracts archives.
func (m *Manager) download(j *Job, ix *share.Index, accts *engine.AccountSet) (string, string) {
	s := m.Settings
	j.mu.Lock()
	planOnly := j.PlanOnly
	j.mu.Unlock()
	// One pass over the share's files that keeps only what the job needs: how many there
	// are, a listing for small shares, the picked files and the share's top folder.
	// (Loading a share of 2.7 million files whole took 1-2 GB for as long as the job ran.)
	var (
		count    int
		listing  = []FileInfo{} // nil once there are more than filesKeep
		chosen   []share.FileEntry
		paths    []string
		shareTop topFolder
	)
	// a selection in a big share: its files found through the share's folder tree, not by
	// reading every file (25 s at each start of a pick of a few systems of 4 million files)
	picked := false
	if sum, err := ix.Summary(); err == nil && j.FileSel != nil && !planOnly && sum.Files > filesKeep {
		var folders, files []string
		for _, p := range j.FileSel {
			if d, ok := strings.CutSuffix(p, "/"); ok {
				folders = append(folders, d)
			} else {
				files = append(files, p)
			}
		}
		sel, ok, err := ix.Selected(context.Background(), folders, files)
		if err != nil {
			return "failed", err.Error()
		}
		if picked = ok; ok {
			for _, f := range sel {
				if f.Downloadable() {
					chosen = append(chosen, f)
					paths = append(paths, f.Path)
				}
			}
			count, listing = int(sum.Files), nil
			if top, err := ix.TopFolder(); err == nil {
				shareTop = topFolder{first: top, n: 1, none: top == ""}
			}
		}
	}
	var err error
	if !picked {
		err = ix.EachFile(func(f share.FileEntry) error {
			if !f.Downloadable() {
				return nil
			}
			count++
			if listing != nil {
				if count > filesKeep {
					listing = nil
				} else {
					listing = append(listing, FileInfo{f.Path, f.Size, f.SegCount, f.Packed()})
				}
			}
			shareTop.add(f.Path)
			if !planOnly && j.Wants(f.Path) {
				chosen = append(chosen, f)
				paths = append(paths, f.Path)
			}
			return nil
		})
	}
	if err != nil {
		return "failed", err.Error()
	}
	j.mu.Lock()
	j.FileCount, j.Files, j.PlanOnly = count, listing, false
	j.mu.Unlock()
	if planOnly {
		return "stopped", fmt.Sprintf("%d file(s) listed: choose files, then Resume", count)
	}
	if len(chosen) == 0 {
		return "failed", "no files selected"
	}
	// the folder the job folder stands in for (see Job.Layout)
	top := commonTop(paths)
	if j.Layout == LayoutShare {
		top = shareTop.top()
	}
	j.mu.Lock()
	if j.NameAuto && top != "" {
		j.Name, j.NameAuto = safeName(top), false
	}
	// a job carrying on keeps the folder its finished files are in (one from before categories
	// went is in <download folder>/<category>/<name>); else its folder by its name
	if j.Library == "" && (j.OutDir == "" || m.Store.DoneDistinct([]string{j.ID}) == 0) {
		j.OutDir = JobOutDir(s, j.Name)
	}
	j.Size = 0
	for _, f := range chosen {
		j.Size += f.Size
	}
	j.mu.Unlock()
	m.mu.Lock()
	for _, o := range m.jobs {
		if o != j && o.Link != j.Link && o.OutDir != "" && j.Library == "" && o.Library == "" && strings.EqualFold(o.OutDir, j.OutDir) {
			lnk, _ := share.ParseLink(j.Link)
			j.Name = fmt.Sprintf("%s [%s]", j.Name, lnk.FolderID[:8])
			j.OutDir = JobOutDir(s, j.Name)
			break
		}
	}
	var clash *Job
	for _, o := range m.jobs {
		// jobs into a library share its folder, each with files of its own (Job.Dest)
		if o != j && runningStates[o.State] && o.OutDir != "" && j.Library == "" && o.Library == "" && strings.EqualFold(o.OutDir, j.OutDir) {
			clash = o
		}
	}
	m.mu.Unlock()
	if clash != nil {
		return "failed", "output folder in use by running job " + clash.ID
	}
	for j.Library != "" { // into a library: an earlier job writing some of the same files goes first
		o := m.sameFiles(j)
		if o == nil {
			break
		}
		j.mu.Lock()
		j.Detail = "waiting for " + o.Label() + ", which puts some of the same files in the library"
		j.mu.Unlock()
		if j.cancel.Load() {
			return "stopped", "stopped"
		}
		time.Sleep(2 * time.Second)
	}
	j.mu.Lock()
	j.Detail = ""
	j.mu.Unlock()
	if err := os.MkdirAll(j.OutDir, 0o755); err != nil {
		return "failed", err.Error()
	}
	if j.cancel.Load() {
		return "stopped", "stopped while planning"
	}
	outPath := func(f share.FileEntry) string {
		if j.Dest != nil { // into a library: where it was given a place (keys use /)
			return j.Dest[strings.ReplaceAll(f.Path, "\\", "/")]
		}
		return filepath.Join(j.OutDir, SafeRelPath(StripTop(f.Path, top)))
	}
	// what earlier runs finished, read once: a look-up per file took seconds for a job of
	// 90,000 small files, and it's looked at four times before anything downloads
	done := m.Store.DoneSet(j.ID)
	// files already in place (an earlier download, a copy): checked, then counted as done
	existing := map[string]bool{}
	if j.Existing != ExistingRedownload {
		n, changed, bytes, err := m.skipExisting(j, chosen, outPath, j.Existing == ExistingVerify, done, existing)
		if err != nil {
			return "stopped", "stopped while checking files already on disk"
		}
		j.mu.Lock()
		if !j.AlreadyKnown { // the first run: what it found replaces the review's count
			j.Already, j.AlreadyFiles, j.AlreadyKnown = 0, 0, true
		}
		j.Already, j.AlreadyFiles = j.Already+bytes, j.AlreadyFiles+n // (a run after a stop finds only what turned up since)
		j.mu.Unlock()
		if n > 0 {
			kept := ""
			if changed > 0 {
				kept = fmt.Sprintf(" (%d changed since they were downloaded: kept as they are)", changed)
			}
			m.Log(fmt.Sprintf("%s: %d file(s), %.2f GB already on disk, not downloaded again%s", j.Label(), n, float64(bytes)/1e9, kept))
		}
	}
	// outputs are sparse, so a full disk would otherwise only show up mid-download. With Keep
	// free on, the disk guard pauses downloads before the disk fills and carries on once
	// there's room (throttle.go), so the job starts and waits like the rest; with it off,
	// it fails now instead of when the disk is full.
	var need int64
	for _, f := range chosen {
		if !done[f.Path] {
			need += f.Size
		}
	}
	guarded := m.Settings.MinFreeGB > 0 && m.inDownloads(j.OutDir) // the guard watches the download folder's drive
	if free, err := DiskFree(j.OutDir); err == nil && need > free && guarded {
		m.Log(fmt.Sprintf("%s: needs %.2f GiB, %.2f GiB free in %s: downloads pause when %d GB is left, and carry on once there's room",
			j.Label(), float64(need)/(1<<30), float64(free)/(1<<30), j.OutDir, m.Settings.MinFreeGB))
	} else if err == nil && need > free {
		msg := fmt.Sprintf("needs %.2f GiB, only %.2f GiB free in %s (Keep free is off, so it can't wait for room)", float64(need)/(1<<30), float64(free)/(1<<30), j.OutDir)
		partial := false
		_ = filepath.WalkDir(j.OutDir, func(p string, d os.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(p, ".usnfetch") {
				partial = true
				return filepath.SkipAll
			}
			return nil
		})
		if !partial {
			return "failed", msg
		}
		m.Log("warning: " + msg + " (partial files already on disk, continuing)")
	}
	// finished files go into job_done a batch at a time, every second: a write each held up the
	// connections' goroutines, and a job can have 90,000 small files. Ones that don't make it
	// in (a crash) are found on disk next time, finished (no checkpoint beside them).
	var doneMu sync.Mutex
	var pending []string
	flushDone := func() {
		doneMu.Lock()
		batch := pending
		pending = nil
		doneMu.Unlock()
		if len(batch) == 0 {
			return
		}
		if added, err := m.Store.MarkDoneMany(j.ID, batch); err == nil {
			j.mu.Lock()
			j.doneCount += added
			j.mu.Unlock()
		}
	}
	markDone := func(path string) {
		doneMu.Lock()
		pending = append(pending, path)
		full := len(pending) >= 1000
		doneMu.Unlock()
		if full {
			flushDone()
		}
	}
	stopTick, ticked := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ticked)
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				flushDone()
			case <-stopTick:
				return
			}
		}
	}()
	allDone := sync.OnceFunc(func() { // before anything reads job_done for this run's files
		close(stopTick)
		<-ticked
		flushDone()
	})
	defer allDone()
	j.mu.Lock()
	j.State = "downloading"
	j.mu.Unlock()
	m.SaveState()
	pool := engine.NewPool(accts)
	pool.Bulk = true // all running downloads share each provider's connections, and give way to previews and checks
	defer pool.Close()
	jlog := m.jobLog(j)
	type bad struct{ name, why string }
	var bads []bad
	gaveUp := false // the engine stopped itself (a full disk, the provider turning it away): the rest would fail the same way
	results := map[string]map[string]any{}
	segN := 0
	// a pick of systems downloads their games first, then what goes with them, then the rest
	// (Job.Order): tier by tier, each tier's files in the share's order
	tiers := len(j.Order) + 1
	tierOf := map[string]int{}
	if tiers > 1 {
		for _, f := range chosen {
			tierOf[f.Path] = j.tier(f.Path)
		}
		sort.SliceStable(chosen, func(a, b int) bool { return tierOf[chosen[a].Path] < tierOf[chosen[b].Path] })
	}
	var segmented, whole []share.FileEntry
	for _, f := range chosen {
		if f.SegCount > 0 {
			segmented = append(segmented, f)
		} else {
			whole = append(whole, f)
		}
	}
	// the job's state is saved now and then, not after every file: each finished file is in
	// job_done already (a job of 150,000 small files rewrote its 3 MB state for every one)
	var saveMu sync.Mutex
	lastSave := time.Now()
	saveSoon := func() {
		saveMu.Lock()
		due := time.Since(lastSave) > 5*time.Second
		if due {
			lastSave = time.Now()
		}
		saveMu.Unlock()
		if due {
			m.SaveState()
		}
	}
	// files with the same content (SHA-256 and size: a sample set in four emulators' folders)
	// download once; the others are copied from it
	content := func(f share.FileEntry) string {
		if f.SHA256 == "" || f.Size == 0 {
			return ""
		}
		return fmt.Sprintf("%s %d", strings.ToLower(f.SHA256), f.Size)
	}
	copies := map[string][]share.FileEntry{} // a file downloaded -> the files with its content
	first := map[string]string{}             // content -> the file downloaded for it
	finished := map[string]share.FileEntry{} // content -> a file with it already done
	var fetch []share.FileEntry
	for _, f := range segmented {
		c := content(f)
		if done[f.Path] {
			j.addBytes(f.Size)
			if c != "" {
				finished[c] = f
			}
			continue
		}
		if p, ok := first[c]; ok && c != "" {
			copies[p] = append(copies[p], f)
			continue
		}
		if c != "" {
			first[c] = f.Path
		}
		fetch = append(fetch, f)
	}
	// copyTo: a finished file's copies; the ones that couldn't be copied
	copyTo := func(src share.FileEntry, dsts []share.FileEntry) (failed []share.FileEntry) {
		for _, d := range dsts {
			if j.cancel.Load() { // stopping: the rest wait for the next run
				break
			}
			if err := copyFile(outPath(src), outPath(d)); err != nil {
				jlog(fmt.Sprintf("copying %s to %s: %v (downloading it instead)", src.Path, d.Path, err))
				failed = append(failed, d)
				continue
			}
			markDone(d.Path)
			j.addBytes(d.Size)
		}
		return failed
	}
	var again []share.FileEntry // copies that couldn't be made: downloaded after the rest
	if len(finished) > 0 {      // content already downloaded in an earlier run
		left := fetch[:0]
		for _, f := range fetch {
			// only from a file still the share's size: one changed since (kept as it is) isn't
			// the share's content any more
			if src, ok := finished[content(f)]; ok && !j.cancel.Load() && sizeIs(outPath(src), src.Size) {
				j.mu.Lock()
				j.current = "copying " + filepath.Base(outPath(f))
				j.mu.Unlock()
				again = append(again, copyTo(src, append([]share.FileEntry{f}, copies[f.Path]...))...)
				continue
			}
			left = append(left, f)
		}
		fetch = left
	}
	conns := accts.Connections()
	var run *sideBySide // the files downloading side by side: one per tier
	var mu sync.Mutex   // bads, results, segN, gaveUp, again
	var wg sync.WaitGroup
	one := func(f share.FileEntry, out, rel string, w int, release func()) {
		fail := func(why string) { // it can't be planned: its copies may download from their own articles
			mu.Lock()
			bads = append(bads, bad{rel, why})
			again = append(again, copies[f.Path]...)
			mu.Unlock()
		}
		plan, err := ix.Plan(f)
		if err != nil {
			fail(err.Error())
			return
		}
		eng, err := engine.NewEngine(plan, out, pool, jlog)
		if err != nil {
			fail(err.Error())
			return
		}
		eng.MissingRetries, eng.Verify, eng.MaxConns, eng.Tap, eng.Fetched = s.MissingRetries, s.Verify, w, run.stats, release
		eng.Quiet = f.Size < 64<<20 // the job's log isn't three lines for every small file
		run.add(eng)
		res := eng.Run()
		run.remove(eng)
		r := map[string]any{"done": res.Done, "segments": res.Segments, "missing": res.Missing, "avg_MiBps": res.AvgMiBps}
		if res.SHA256OK != nil {
			r["sha256_ok"] = *res.SHA256OK
		}
		ok := res.Complete && (res.SHA256OK == nil || *res.SHA256OK)
		mu.Lock()
		segN++
		if !ok && len(results) < 200 {
			results[f.Path] = r
		}
		switch {
		case ok:
		case res.Fatal != "": // the engine stopped itself (a full disk, the provider turning it away): the rest would fail the same way
			bads = append([]bad{{rel, res.Fatal}}, bads...)
			gaveUp = true
		case !eng.Stopped():
			why := "incomplete"
			switch {
			case len(res.Missing) > 0:
				why = fmt.Sprintf("%d segment(s) missing on every copy", len(res.Missing))
			case res.Failed[-1] != "": // the file itself (its checkpoint, making it, writing it out)
				why = res.Failed[-1]
			case len(res.Failed) > 0:
				why = fmt.Sprintf("%d segment(s) failed decrypt", len(res.Failed))
			case res.SHA256OK != nil && !*res.SHA256OK:
				why = "sha256 mismatch"
			}
			bads = append(bads, bad{rel, why})
			again = append(again, copies[f.Path]...) // the same content may download whole from their own articles
		}
		mu.Unlock()
		if res.Fatal != "" {
			run.Stop()
		}
		if ok {
			markDone(f.Path)
			j.addBytes(f.Size)
			if failed := copyTo(f, copies[f.Path]); len(failed) > 0 {
				mu.Lock()
				again = append(again, failed...)
				mu.Unlock()
			}
			saveSoon()
		}
	}
	started := len(segmented) - len(fetch) // done before, or copies: "file X of Y" counts them
	runAll := func(list []share.FileEntry) {
		for _, f := range list {
			if j.cancel.Load() || run.isStopped() {
				break
			}
			w := int(min(int64(conns), max(1, f.SegCount))) // a big file takes every connection, so it waits for the others
			if !run.take(w) {
				break
			}
			out := outPath(f)
			_ = os.MkdirAll(filepath.Dir(out), 0o755)
			rel, _ := filepath.Rel(j.OutDir, out)
			started++
			j.mu.Lock()
			j.filePos = [2]int{min(started, len(chosen)), len(chosen)} // (a copy downloaded after all counts twice)
			j.current = rel
			j.mu.Unlock()
			release := sync.OnceFunc(func() { run.give(w) }) // when its segments are in: before the file is checked
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer release()
				one(f, out, rel, w, release)
			}()
		}
		wg.Wait()
	}
	sideBySide := func(list []share.FileEntry) {
		run = newSideBySide(conns)
		m.setTask(j, run)
		if j.cancel.Load() {
			run.Stop()
		}
		runAll(list)
		m.setTask(j, nil)
	}
	// small files packed several to an article: each article holding a wanted one is fetched
	// once, with every wanted file in it
	var packedLeft []share.FileEntry
	for _, f := range whole {
		if done[f.Path] {
			j.addBytes(f.Size)
			started++ // "file X of Y" counts them, as it does the others done before
		} else {
			packedLeft = append(packedLeft, f)
		}
	}
	packedRan := false
	var packedFiles, packedDone, packedMissing, packedFailed int
	fetchPacked := func(todo []share.FileEntry) (carryOn bool) {
		var wanted []engine.Wanted
		for _, f := range todo {
			if f.Pack == nil { // 0-byte file: nothing to fetch
				if err := engine.WriteWhole(outPath(f), nil); err == nil {
					markDone(f.Path)
				}
			} else {
				wanted = append(wanted, engine.Wanted{File: f, Out: outPath(f)})
			}
		}
		if len(wanted) == 0 {
			return true
		}
		j.mu.Lock()
		j.filePos = [2]int{min(started+1, len(chosen)), len(chosen)}
		j.current = fmt.Sprintf("%d small file(s)", len(wanted))
		j.mu.Unlock()
		pf, err := engine.NewPackFetcher(ix, wanted, pool, jlog)
		if err != nil {
			bads = append(bads, bad{fmt.Sprintf("%d small file(s)", len(wanted)), err.Error()})
			gaveUp = true
			return false
		}
		pf.MissingRetries = s.MissingRetries
		pf.OnFile = func(fe share.FileEntry, out string) { // from every connection's goroutine
			markDone(fe.Path)
			saveSoon()
		}
		m.setTask(j, pf)
		if j.cancel.Load() {
			pf.Stop()
		}
		r := pf.Run()
		m.setTask(j, nil)
		packedRan = true
		packedFiles, packedDone, packedMissing, packedFailed = packedFiles+r.Files, packedDone+len(r.Done), packedMissing+len(r.Missing), packedFailed+len(r.Failed)
		landed := map[string]bool{}
		for _, p := range r.Done {
			landed[p] = true
		}
		for _, w := range wanted {
			if landed[w.File.Path] {
				j.addBytes(w.File.Size)
			}
		}
		started += len(wanted)
		m.SaveState()
		if r.Fatal != "" {
			bads = append(bads, bad{fmt.Sprintf("%d small file(s)", len(wanted)-len(r.Done)), r.Fatal})
			gaveUp = true
			return false
		}
		if pf.Stopped() {
			return false
		}
		keys := func(mm map[string]string) []string {
			var ks []string
			for k := range mm {
				ks = append(ks, k)
			}
			sort.Strings(ks)
			return ks
		}
		for _, p := range keys(r.Missing) {
			bads = append(bads, bad{p, r.Missing[p]})
		}
		for _, p := range keys(r.Failed) {
			bads = append(bads, bad{p, r.Failed[p]})
		}
		return true
	}
	for t := 0; t < tiers && !j.cancel.Load() && !gaveUp; t++ {
		var list []share.FileEntry
		for _, f := range fetch {
			if tierOf[f.Path] == t {
				list = append(list, f)
			}
		}
		sideBySide(list)
		if j.cancel.Load() || gaveUp {
			break
		}
		// this tier's packed files, and a later tier's in the same articles
		packs := map[int64]bool{}
		for _, f := range packedLeft {
			if tierOf[f.Path] == t && f.Pack != nil {
				packs[*f.Pack] = true
			}
		}
		var todo, left []share.FileEntry
		for _, f := range packedLeft {
			if tierOf[f.Path] == t || f.Pack != nil && packs[*f.Pack] {
				todo = append(todo, f)
			} else {
				left = append(left, f)
			}
		}
		packedLeft = left
		if len(todo) > 0 && !fetchPacked(todo) {
			break
		}
	}
	if len(again) > 0 && !j.cancel.Load() && !gaveUp {
		sideBySide(again)
	}
	allDone()
	m.SaveState()
	res := map[string]any{"files": results, "segmented_files": segN}
	if packedRan {
		res["packed"] = map[string]any{"files": packedFiles, "done": packedDone, "missing": packedMissing, "failed": packedFailed}
	}
	j.mu.Lock()
	j.Result = res
	j.mu.Unlock()
	if j.cancel.Load() {
		now, n := m.Store.DoneSet(j.ID), 0 // with this run's
		for _, f := range chosen {
			if now[f.Path] {
				n++
			}
		}
		return "stopped", fmt.Sprintf("stopped: %d/%d file(s) done (resumable)", n, len(chosen))
	}
	if len(bads) > 0 {
		return "failed", fmt.Sprintf("%d file(s) incomplete; %s: %s", len(bads), bads[0].name, bads[0].why)
	}
	mode := j.ExtractMode
	if mode == "" {
		mode = s.DefaultExtractMode()
	}
	if mode == ExtractOff {
		if len(existing) > 0 {
			return "completed", fmt.Sprintf("%d file(s) (%d already on disk)", len(chosen), len(existing))
		}
		return "completed", fmt.Sprintf("%d file(s)", len(chosen))
	}
	j.mu.Lock()
	j.State, j.current = "extracting", ""
	j.mu.Unlock()
	pw := j.ArchivePassword
	if pw == "" {
		pw = j.Password
	}
	// only this job's files: other downloads of the same share share the folder
	var written []string
	for _, f := range chosen {
		if extract.LooksLikeVolume(f.Path) { // files already on disk too: the selection asked for extraction
			written = append(written, outPath(f))
		}
	}
	xr := extract.Extract(j.OutDir, m.Log, extract.Options{Password: pw, DeleteArchives: s.DeleteArchives, SevenZip: s.SevenZipPath,
		Unrar: s.UnrarPath, Standalone: mode == ExtractAll, Only: append([]string{}, written...)})
	j.mu.Lock()
	r := maps.Clone(j.Result) // a new map: View(true) hands the old one out to be read unlocked
	if r == nil {
		r = map[string]any{}
	}
	r["extract"] = xr
	j.Result = r
	j.mu.Unlock()
	detail := fmt.Sprintf("%d file(s)", len(chosen))
	if len(existing) > 0 {
		detail += fmt.Sprintf(" (%d already on disk)", len(existing))
	}
	switch {
	case len(xr.OK) > 0:
		detail += fmt.Sprintf(", %d archive set(s) extracted", len(xr.OK))
	case len(xr.Failed) == 0 && xr.Kept == 0:
		detail += ", no archives"
	}
	if xr.Kept > 0 {
		detail += fmt.Sprintf(", %d single .zip/.7z kept as they are", xr.Kept)
	}
	if len(xr.Failed) > 0 { // every file is downloaded and verified: the job is done, with a warning
		var names []string
		for k := range xr.Failed {
			names = append(names, k)
		}
		sort.Strings(names)
		var warn []string
		for _, n := range names {
			warn = append(warn, fmt.Sprintf("extract failed: %s: %s", n, xr.Failed[n]))
		}
		j.mu.Lock()
		j.Warnings = warn
		j.mu.Unlock()
		detail += fmt.Sprintf(", extract failed for %d set(s) (%s)", len(names), names[0])
	}
	return "completed", detail
}

// Handling of files already at a job's output path.
const (
	ExistingSkip       = "skip"       // no checkpoint beside it: counted as done, whatever its size (the default; changed since, it's kept)
	ExistingVerify     = "verify"     // ... and the SHA-256 must match the share's
	ExistingRedownload = "redownload" // download everything again
)

// skipExisting marks as done the chosen files already complete at their output path
// (one directory listing per folder; verify also hashes them). existing and done (what the
// job finished before) get their paths.
func (m *Manager) skipExisting(j *Job, chosen []share.FileEntry, outPath func(share.FileEntry) string, verify bool, done, existing map[string]bool) (n, changed int, bytes int64, err error) {
	byDir := map[string][]int{}
	var dirs []string
	for i, f := range chosen {
		if done[f.Path] {
			continue
		}
		d := filepath.Dir(outPath(f))
		if _, ok := byDir[d]; !ok {
			dirs = append(dirs, d)
		}
		byDir[d] = append(byDir[d], i)
	}
	var paths []string
	checked, total := 0, 0
	for _, d := range dirs {
		total += len(byDir[d])
	}
	for _, d := range dirs {
		if j.cancel.Load() {
			return 0, 0, 0, errors.New("stopped")
		}
		ents, err := os.ReadDir(d)
		checked += len(byDir[d])
		if err != nil {
			continue
		}
		sizes := map[string]int64{}
		for _, e := range ents {
			if e.Type().IsRegular() {
				if info, err := e.Info(); err == nil {
					sizes[strings.ToLower(e.Name())] = info.Size()
				}
			}
		}
		for _, i := range byDir[d] {
			f := chosen[i]
			name := strings.ToLower(filepath.Base(outPath(f)))
			sz, ok := sizes[name]
			if !ok {
				continue
			}
			if _, partial := sizes[name+".usnfetch"]; partial { // still downloading: it carries on
				continue
			}
			// a file without a checkpoint beside it was finished (usnfetch writes them whole or
			// with one); one of another size has been changed since, by the front-end (its game
			// list) or by hand (settings): it's kept as it is, unless the job checks them
			if sz != f.Size {
				if verify {
					continue
				}
				changed++
			} else if verify && f.SHA256 != "" {
				j.mu.Lock()
				j.current = "verifying " + filepath.Base(outPath(f))
				j.mu.Unlock()
				if sum, err := fileSHA256(outPath(f)); err != nil || !strings.EqualFold(sum, f.SHA256) {
					continue
				}
				if j.cancel.Load() {
					return 0, 0, 0, errors.New("stopped")
				}
			}
			paths = append(paths, f.Path)
			existing[f.Path] = true
			bytes += f.Size
		}
		j.mu.Lock()
		if !verify {
			j.current = fmt.Sprintf("checking files already on disk: %d/%d", checked, total)
		}
		j.mu.Unlock()
	}
	if len(paths) > 0 {
		added, err := m.Store.MarkDoneMany(j.ID, paths)
		if err != nil {
			return 0, 0, 0, err
		}
		j.mu.Lock()
		j.doneCount += added
		j.current = ""
		j.mu.Unlock()
		for _, p := range paths {
			done[p] = true
		}
	}
	return len(paths), changed, bytes, nil
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// IsDone (for views): whether a job finished a share path.
func (m *Manager) IsDone(jobID, path string) bool { return m.Store.IsDone(jobID, path) }

// Jobs returns every job (for catalog status).
func (m *Manager) Jobs() []*Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Job, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, m.jobs[id])
	}
	return out
}

// OutputRoot is a folder a job of a share wrote into, and the share folder it stands in
// for (dropped from share paths there; "" = none).
type OutputRoot struct {
	Dir, Strip string
}

// OutputRoots: where the jobs of a share put its files.
func (m *Manager) OutputRoots(link, shareTop string) []OutputRoot {
	var out []OutputRoot
	for _, j := range m.Jobs() {
		j.mu.Lock()
		if j.Link == link && j.OutDir != "" {
			strip := shareTop
			if j.Layout != LayoutShare {
				strip = legacyTop(j.FileSel, shareTop)
			}
			out = append(out, OutputRoot{j.OutDir, strip})
		}
		j.mu.Unlock()
	}
	return out
}

// legacyTop: the folder older versions dropped for a selection (the one its files share).
func legacyTop(sel []string, shareTop string) string {
	if sel == nil {
		return shareTop
	}
	first := ""
	for i, p := range sel {
		parts := pathSep.Split(strings.Trim(p, `/\`), -1)
		if len(parts) < 2 && !strings.HasSuffix(p, "/") {
			return ""
		}
		if i == 0 {
			first = parts[0]
		} else if parts[0] != first {
			return ""
		}
	}
	return first
}

// sameDest: two library jobs that put the same files in the same places.
func sameDest(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// sameFiles: a library job added before j, still running, that writes any file j writes.
func (m *Manager) sameFiles(j *Job) *Job {
	mine := make(map[string]bool, len(j.Dest))
	for _, d := range j.Dest {
		mine[strings.ToLower(d)] = true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, o := range m.jobs {
		if o == j || o.Library != j.Library || o.Added > j.Added || (o.Added == j.Added && o.ID > j.ID) {
			continue
		}
		o.mu.Lock()
		running := runningStates[o.State]
		o.mu.Unlock()
		if !running {
			continue
		}
		for _, d := range o.Dest {
			if mine[strings.ToLower(d)] {
				return o
			}
		}
	}
	return nil
}
