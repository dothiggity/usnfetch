package app

import (
	"io"
	"os"
	"path/filepath"
	"sync"

	"usnfetch/internal/engine"
)

// A job's segmented files download side by side: each takes as many connections as it has
// segments (up to all of them), and files start while connections are free. One at a time,
// a build's tens of thousands of small files (themes, BIOS sets) each waited on one
// connection while the rest sat idle. A file as big as the connections goes on its own, as
// before.

// sideBySide: the files downloading at once, watched and stopped as one task (engine.Task).
type sideBySide struct {
	stats   *engine.Stats // every file's bytes in flight, what they fetched and how fast
	mu      sync.Mutex
	cond    *sync.Cond
	free    int // connections no file has taken
	engines map[*engine.Engine]bool
	stopped bool
}

func newSideBySide(conns int) *sideBySide {
	r := &sideBySide{stats: engine.NewStats(0, 0), free: max(1, conns), engines: map[*engine.Engine]bool{}}
	r.cond = sync.NewCond(&r.mu)
	return r
}

func (r *sideBySide) Progress() (*engine.Stats, string) { return r.stats, "downloading" }

// Stop stops every file running and starts no more.
func (r *sideBySide) Stop() {
	r.mu.Lock()
	r.stopped = true
	for e := range r.engines {
		e.Stop()
	}
	r.cond.Broadcast()
	r.mu.Unlock()
}

func (r *sideBySide) isStopped() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopped
}

// take waits for n free connections and takes them; false once stopped.
func (r *sideBySide) take(n int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for !r.stopped && r.free < n {
		r.cond.Wait()
	}
	if r.stopped {
		return false
	}
	r.free -= n
	return true
}

func (r *sideBySide) give(n int) {
	r.mu.Lock()
	r.free += n
	r.cond.Broadcast()
	r.mu.Unlock()
}

// add: a file starting (it's stopped at once when the rest are); remove: it ended.
func (r *sideBySide) add(e *engine.Engine) {
	r.mu.Lock()
	r.engines[e] = true
	if r.stopped {
		e.Stop()
	}
	r.mu.Unlock()
}

func (r *sideBySide) remove(e *engine.Engine) {
	r.mu.Lock()
	delete(r.engines, e)
	r.mu.Unlock()
}

// sizeIs: path is a file of that size.
func sizeIs(path string, size int64) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Size() == size
}

// copyFile copies a finished file to another place in the job (the same content under
// another name: it's downloaded once), through a temporary file, so a copy cut short is
// never taken for a finished one. A checkpoint left there by an earlier try goes.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".usnfetch-copy"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	os.Remove(dst + ".usnfetch")
	return nil
}
