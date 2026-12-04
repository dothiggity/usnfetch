package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"usnfetch/internal/app"
	"usnfetch/internal/share"
)

// ---- what of a share is already on this machine --------------------------------------
//
// A share's files can be in the folders its jobs wrote (older jobs laid them out a little
// differently) and in the folder a new download of it would use. A file counts as there
// when a file of its name and size is in place with no download checkpoint beside it.

// destination: the job folder name, whether it was derived, and the share's top folder
// that a new download of this share would use.
func (s *Server) destination(ss *session, ix *share.Index, name string) (string, bool, string) {
	name = s.jobNameFor(ss, name)
	auto := name == ""
	top, _ := ix.TopFolder()
	if auto {
		if top != "" {
			name = top
		} else if l, err := share.ParseLink(ss.Link); err == nil {
			name = "USN_" + l.FolderID[:min(12, len(l.FolderID))]
		}
	}
	return name, auto, top
}

// diskSpace: the free space and the size of the drive a folder is on (nil when unknown).
func diskSpace(dir string) (free, total any) {
	if n, err := app.DiskFree(dir); err == nil {
		free = n
	}
	if n, err := app.DiskTotal(dir); err == nil && n > 0 {
		total = n
	}
	return free, total
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func (s *Server) localRoots(ss *session, ix *share.Index) []app.OutputRoot {
	name, _, top := s.destination(ss, ix, "")
	roots := append(s.M.OutputRoots(ss.Link, top), app.OutputRoot{Dir: app.JobOutDir(s.M.Settings, name), Strip: top})
	// downloads from before categories went: <download folder>/<category>/<name>
	base := filepath.Base(app.JobOutDir(s.M.Settings, name))
	if ents, err := os.ReadDir(s.M.Settings.CompleteDir); err == nil {
		for _, e := range ents {
			if p := filepath.Join(s.M.Settings.CompleteDir, e.Name(), base); e.IsDir() && isDir(p) {
				roots = append(roots, app.OutputRoot{Dir: p, Strip: top})
			}
		}
	}
	seen := map[string]bool{}
	var out []app.OutputRoot
	for _, r := range roots {
		k := strings.ToLower(r.Dir) + "|" + r.Strip
		if !seen[k] {
			seen[k] = true
			out = append(out, r)
		}
	}
	return out
}

// listings caches directory listings for one request: lower-cased name -> size (-1 = folder).
type listings map[string]map[string]int64

func (l listings) get(dir string) map[string]int64 {
	k := strings.ToLower(dir)
	if m, ok := l[k]; ok {
		return m
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		l[k] = nil
		return nil
	}
	m := make(map[string]int64, len(ents))
	for _, e := range ents {
		if e.IsDir() {
			m[strings.ToLower(e.Name())] = -1
		} else if info, err := e.Info(); err == nil {
			m[strings.ToLower(e.Name())] = info.Size()
		}
	}
	l[k] = m
	return m
}

func localPath(r app.OutputRoot, sharePath string) string {
	return filepath.Join(r.Dir, app.SafeRelPath(app.StripTop(sharePath, r.Strip)))
}

var localRank = map[string]int{"": 0, "differs": 1, "partial": 2, "some": 2, "ok": 3}

// fileState: "ok" (in place), "partial" (a download of it is under way or stopped),
// "differs" (a file of that name but another size: changed since, a download keeps it), "" (not there).
func fileState(ls listings, roots []app.OutputRoot, sharePath string, size int64) string {
	best := ""
	for _, r := range roots {
		p := localPath(r, sharePath)
		m := ls.get(filepath.Dir(p))
		if m == nil {
			continue
		}
		name := strings.ToLower(filepath.Base(p))
		sz, ok := m[name]
		st := ""
		switch {
		case !ok || sz < 0:
			continue
		case hasKey(m, name+".usnfetch"):
			st = "partial"
		case sz == size:
			st = "ok"
		default:
			st = "differs"
		}
		if localRank[st] > localRank[best] {
			best = st
		}
	}
	return best
}

func hasKey(m map[string]int64, k string) bool { _, ok := m[k]; return ok }

// ---- how many files a download folder holds, folder by folder ------------------------

// tally: the files under each folder of one download folder (keys: lower-cased paths),
// counted in one walk. A file with a checkpoint beside it (still downloading) isn't counted,
// nor are the checkpoints and temporary files.
type tally struct {
	at    time.Time
	files map[string]int64
	whole map[string]bool // its whole tree was counted (false: the walk ran out of budget, so files is a floor)
}

// tallies keeps each download folder's tally for a little while: a build's page lists
// folder after folder, and the catalog asks about every share it has a folder for.
type tallies struct {
	mu sync.Mutex
	m  map[string]*tally
}

const (
	tallyFor    = 30 * time.Second
	tallyBudget = 400_000 // entries one walk looks at (about 4 s); past that, counts are floors
)

func tallyKey(dir string) string { return strings.ToLower(filepath.Clean(dir)) }

// count: the files under dir (whole: all of them were counted; false: n is a floor) and
// whether it's there at all. A fresh count of dir or of a folder it's in is used; otherwise
// dir is counted now.
func (ts *tallies) count(dir string) (n int64, whole, there bool) {
	k := tallyKey(dir)
	sep := string(filepath.Separator)
	ts.mu.Lock()
	for root, t := range ts.m {
		if time.Since(t.at) >= tallyFor || k != root && !strings.HasPrefix(k, strings.TrimSuffix(root, sep)+sep) {
			continue
		}
		if n, ok := t.files[k]; ok || k == root || t.whole[root] { // (counted in full without it: it isn't there)
			ts.mu.Unlock()
			return n, t.whole[k], ok
		}
	}
	ts.mu.Unlock()
	t := countTree(dir, tallyBudget)
	ts.mu.Lock()
	if ts.m == nil {
		ts.m = map[string]*tally{}
	}
	for r, old := range ts.m { // the stale ones go
		if time.Since(old.at) >= tallyFor {
			delete(ts.m, r)
		}
	}
	ts.m[k] = t
	ts.mu.Unlock()
	n, there = t.files[k]
	return n, t.whole[k], there
}

// forget drops what was counted (a download finished or files went: the next look counts again).
func (ts *tallies) forget() {
	ts.mu.Lock()
	ts.m = nil
	ts.mu.Unlock()
}

func countTree(root string, budget int) *tally {
	t := &tally{at: time.Now(), files: map[string]int64{}, whole: map[string]bool{}}
	var walk func(dir string) (int64, bool)
	walk = func(dir string) (int64, bool) {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return 0, false
		}
		budget -= len(ents)
		var n int64
		whole := true
		names := map[string]bool{}
		var partial []string
		for _, e := range ents {
			name := strings.ToLower(e.Name())
			switch {
			case e.IsDir():
				if budget <= 0 {
					whole = false
					continue
				}
				m, w := walk(filepath.Join(dir, e.Name()))
				n += m
				whole = whole && w
			case !e.Type().IsRegular():
			case strings.HasSuffix(name, ".usnfetch"):
				partial = append(partial, strings.TrimSuffix(name, ".usnfetch"))
			case strings.HasSuffix(name, ".usnfetch.tmp"), strings.HasSuffix(name, ".usnfetch-part"), strings.HasSuffix(name, ".usnfetch-copy"):
			default:
				n++
				names[name] = true
			}
		}
		for _, p := range partial {
			if names[p] {
				n--
			}
		}
		t.files[tallyKey(dir)], t.whole[tallyKey(dir)] = n, whole
		return n, whole
	}
	walk(root)
	return t
}

// folderState says how much of a share folder (of count files) is in the download folder:
// "ok" when it's all there (as many files under it as the share has), "some" with how many
// when only part of it is (more: that many at least, the count ran out of time), "" when none.
func (s *Server) folderState(roots []app.OutputRoot, sharePath string, count int64) (state string, files int64, more bool) {
	for _, r := range roots {
		n, whole, there := s.tallies.count(localPath(r, sharePath))
		if !there {
			continue
		}
		st := "some"
		switch {
		case n >= count:
			st = "ok"
		case n == 0:
			continue
		}
		if localRank[st] > localRank[state] || st == state && n > files {
			state, files, more = st, n, !whole
		}
	}
	if state == "ok" {
		more = false
	}
	return state, files, more
}

// folderJSON: a share folder as the page lists it, with how much of it is on disk.
func (s *Server) folderJSON(roots []app.OutputRoot, name, sharePath string, size, count int64) map[string]any {
	m := map[string]any{"name": name, "path": sharePath, "size": size, "count": count}
	if st, n, more := s.folderState(roots, sharePath, count); st != "" {
		m["local"], m["local_files"] = st, n
		if more {
			m["local_more"] = true
		}
	}
	return m
}

// shareOnDisk counts how much of a selection is already in the folder a download with
// this name would use (what "skip files already on disk" would skip).
func (s *Server) shareOnDisk(w http.ResponseWriter, r *http.Request) (any, error) {
	ss, ix, err := s.ready(r.PathValue("sid"))
	if err != nil {
		return nil, err
	}
	b := body(r)
	sel, err := s.picked(ix, b)
	if err != nil {
		return nil, err
	}
	if b["one_per_game"] == true { // the files the download will have (oneper.go)
		if sysIn, _ := systemsIn(ix, sel); len(sysIn) > 0 {
			if sel, _, _, err = s.pickedOnePerGame(ix, b, sel); err != nil {
				return nil, err
			}
		}
	}
	if sel.count > 400_000 {
		return map[string]any{"counted": false}, nil
	}
	name, _, top := s.destination(ss, ix, strings.TrimSpace(str(b["name"])))
	roots := []app.OutputRoot{{Dir: app.JobOutDir(s.M.Settings, name), Strip: top}}
	ls := listings{}
	var files, partial, changed int64
	var bytes int64
	count := func(p string, size int64) {
		switch fileState(ls, roots, p, size) {
		case "ok":
			files++
			bytes += size
		case "differs": // changed since it was downloaded: a download keeps it as it is (unless it checks)
			files++
			changed++
			bytes += size
		case "partial":
			partial++
		}
	}
	if _, err := os.Stat(roots[0].Dir); err != nil { // nothing to look at when the folder does not exist
		return map[string]any{"counted": true, "files": 0, "bytes": 0, "partial": 0, "changed": 0, "of": sel.count, "dir": roots[0].Dir}, nil
	}
	if len(sel.folders) > 0 {
		err := ix.FilesUnder(r.Context(), sel.folders, func(t share.TreeFile) bool {
			p := t.Name
			if t.Folder != "" {
				p = t.Folder + "/" + t.Name
			}
			count(p, t.Size)
			return true
		})
		if err != nil {
			return nil, err
		}
	}
	for _, p := range sel.exact {
		if size, ok := sel.sizes[p]; ok {
			count(p, size)
		} else if fe, _ := ix.FileByPath(p); fe != nil {
			count(fe.Path, fe.Size)
		}
	}
	return map[string]any{"counted": true, "files": files, "bytes": bytes, "partial": partial, "changed": changed, "of": sel.count, "dir": roots[0].Dir}, nil
}
