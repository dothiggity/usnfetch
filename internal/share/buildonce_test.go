package share

import (
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"usnfetch/internal/nntp"
)

// Two downloads of one share build its index one after the other, never side by side (the
// second one's rename failed, or replaced the file under the first one's open index).
func TestBuildOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.usnindex")
	var now, most, calls atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = buildOnce(path, nil, func(string, ...any) {}, func() (*Index, error) {
				calls.Add(1)
				if n := now.Add(1); n > most.Load() {
					most.Store(n)
				}
				time.Sleep(20 * time.Millisecond)
				now.Add(-1)
				return nil, nil
			})
		}()
	}
	wg.Wait()
	if most.Load() != 1 || calls.Load() != 4 {
		t.Fatalf("%d builds at once at most, %d in all; want 1 and 4", most.Load(), calls.Load())
	}
}

// Stopping a job (or closing a share) while its index is fetched gives the fetch up: no more
// articles are asked for, and one waiting for another download's build stops waiting.
func TestStopGivesUpTheIndex(t *testing.T) {
	stop := make(chan struct{})
	close(stop)
	var dials atomic.Int32
	p := newConnPool(func() (*nntp.Conn, error) { dials.Add(1); return nil, errors.New("no server here") }, 2)
	p.stop = stop
	if _, err := p.fetch([]string{"a@b"}); !errors.Is(err, ErrStopped) || dials.Load() != 0 {
		t.Fatalf("stopped pool: %v, %d dials", err, dials.Load())
	}
	path := filepath.Join(t.TempDir(), "x.usnindex")
	started, release := make(chan struct{}), make(chan struct{})
	go buildOnce(path, nil, func(string, ...any) {}, func() (*Index, error) { close(started); <-release; return nil, nil })
	<-started
	if _, err := buildOnce(path, stop, func(string, ...any) {}, func() (*Index, error) {
		t.Error("built although stopped")
		return nil, nil
	}); !errors.Is(err, ErrStopped) {
		t.Fatalf("waiting for another build: %v", err)
	}
	close(release)
}
