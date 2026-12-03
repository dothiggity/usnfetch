package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"usnfetch/internal/nntp"
	"usnfetch/internal/share"
)

// An index that gives a segment no nonce, or one of the wrong length, fails that segment:
// AES-GCM panics on it, which took the whole program down.
func TestFetchAndDecryptBadNonce(t *testing.T) {
	aead, err := NewAEAD(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range [][]byte{nil, make([]byte, 8), make([]byte, 16)} {
		seg := share.Segment{Msgids: []string{"a@b"}, Nonce: n, Tag: make([]byte, 16)}
		if _, err := FetchAndDecrypt(nil, seg, aead, false); !errors.Is(err, ErrCorrupt) {
			t.Errorf("%d-byte nonce: %v", len(n), err)
		}
	}
}

// preallocate says when the file wasn't there at its full size (a checkpoint for it is
// then out of date), and the checkpoint can be written before anything is marked, so an
// unfinished file always has one beside it.
func TestPreallocateAndCheckpoint(t *testing.T) {
	out := filepath.Join(t.TempDir(), "x.bin")
	logf := func(string, ...any) {}
	f, fresh, err := preallocate(out, 1<<20, logf)
	if err != nil || !fresh {
		t.Fatalf("new file: fresh %v, %v", fresh, err)
	}
	f.Close()
	if f, fresh, err = preallocate(out, 1<<20, logf); err != nil || fresh {
		t.Fatalf("same file again: fresh %v, %v", fresh, err)
	}
	f.Close()
	if f, fresh, err = preallocate(out, 2<<20, logf); err != nil || !fresh {
		t.Fatalf("other size: fresh %v, %v", fresh, err)
	}
	f.Close()

	cp := out + ".usnfetch"
	b := LoadBitmap(cp, 10, "id")
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cp); err != nil {
		t.Fatalf("no checkpoint after Save with nothing marked: %v", err)
	}
	b.Mark(3)
	b.Mark(4)
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := LoadBitmap(cp, 10, "id").Done(); got != 2 {
		t.Fatalf("reloaded %d done, want 2", got)
	}
	b.Reset()
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := LoadBitmap(cp, 10, "id").Done(); got != 0 {
		t.Fatalf("after Reset %d done, want 0", got)
	}
}

// A provider that turns every connection away for refusedFor, with nothing fetched
// meanwhile, has turned the account down; a fetch that works starts the count again, and
// other errors (the network) never count.
func TestRefusals(t *testing.T) {
	old := refusedFor
	refusedFor = 50 * time.Millisecond
	t.Cleanup(func() { refusedFor = old })
	var r refusals
	no := &nntp.LoginError{Server: "news.example", Reply: "481 no"}
	if r.refused(errors.New("dial tcp: connection refused")) {
		t.Fatal("a network error counted as the provider's refusal")
	}
	if r.refused(no) {
		t.Fatal("gave up at the first refusal")
	}
	time.Sleep(60 * time.Millisecond)
	r.good()
	if r.refused(no) {
		t.Fatal("gave up although a fetch worked meanwhile")
	}
	time.Sleep(60 * time.Millisecond)
	if !r.refused(&nntp.RefusedError{Server: "news.example", Greeting: "502 account expired"}) {
		t.Fatal("still trying after refusals for longer than refusedFor")
	}
}

// The checkpoint says only what was marked before the file was synced: a segment marked
// while it synced waits for the next one, so a crash never leaves a hole marked done.
func TestFlushAfterSync(t *testing.T) {
	cp := filepath.Join(t.TempDir(), "x.bin.usnfetch")
	b := LoadBitmap(cp, 10, "id")
	b.Mark(1)
	if err := b.FlushAfter(func() error { b.Mark(2); return nil }); err != nil { // 2 lands mid-sync
		t.Fatal(err)
	}
	got := LoadBitmap(cp, 10, "id")
	if !got.IsDone(1) || got.IsDone(2) {
		t.Fatalf("checkpoint: 1 done %v, 2 done %v; want only 1", got.IsDone(1), got.IsDone(2))
	}
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	if !LoadBitmap(cp, 10, "id").IsDone(2) {
		t.Fatal("the next checkpoint left out the segment marked during the sync")
	}
	b.Mark(3)
	if err := b.FlushAfter(func() error { return errors.New("disk gone") }); err == nil {
		t.Fatal("a failed sync wrote the checkpoint")
	}
	if LoadBitmap(cp, 10, "id").IsDone(3) {
		t.Fatal("checkpoint marked 3 done although the sync failed")
	}
}

// testEngine: an engine for a file of no segments (nothing to fetch), so Run goes straight
// from making the file to checking it.
func testEngine(out string, size int64, sum string) *Engine {
	plan := &share.Plan{Index: &share.Index{SegmentSize: 1 << 20}, File: share.FileEntry{Path: "x.bin", Size: size, SHA256: sum}}
	e := &Engine{Plan: plan, Out: out, Pool: NewPool(&AccountSet{}), Verify: true, stop: make(chan struct{}),
		failed: map[int64]string{}, odd: map[int64]int{}}
	e.bitmap = LoadBitmap(out+".usnfetch", 0, "id")
	return e
}

// A file that couldn't be made at its size isn't left behind without a checkpoint: the job's
// "already on disk" check would take it for a finished file someone changed, and keep it.
func TestRunCheckpointBeforeFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "x.bin")
	res := testEngine(out, 1<<62, "").Run() // no filesystem makes a 4 EiB file
	if len(res.Failed) == 0 {
		t.Fatal("a 4 EiB file was made")
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("the file it couldn't make was left behind")
	}
	if _, err := os.Stat(out + ".usnfetch"); err != nil {
		t.Fatalf("no checkpoint: %v", err)
	}
}

// A file that fails its SHA-256 keeps a checkpoint (it downloads again next time); one that
// passes doesn't.
func TestRunShaMismatchKeepsCheckpoint(t *testing.T) {
	dir := t.TempDir()
	zeros := "01d448afd928065458cf670b60f5a594d735af0172c8d67f22a81680132681ca" // SHA-256 of 10 zero bytes
	bad := filepath.Join(dir, "bad.bin")
	if res := testEngine(bad, 10, strings.Repeat("0", 64)).Run(); res.SHA256OK == nil || *res.SHA256OK {
		t.Fatalf("wrong SHA-256 passed: %+v", res)
	}
	if _, err := os.Stat(bad + ".usnfetch"); err != nil {
		t.Fatalf("a file that failed its SHA-256 has no checkpoint, so it would count as finished: %v", err)
	}
	good := filepath.Join(dir, "good.bin")
	if res := testEngine(good, 10, zeros).Run(); res.SHA256OK == nil || !*res.SHA256OK {
		t.Fatalf("right SHA-256 failed: %+v", res)
	}
	if _, err := os.Stat(good + ".usnfetch"); err == nil {
		t.Fatal("a finished file kept its checkpoint")
	}
}

// A quiet engine (one of a job's thousands of small files) logs nothing when all goes well,
// and names the file in what it does log; one that isn't says what it's doing.
func TestRunQuiet(t *testing.T) {
	dir := t.TempDir()
	var lines []string
	e := testEngine(filepath.Join(dir, "quiet.bin"), 10, "")
	e.Log, e.Quiet = func(s string) { lines = append(lines, s) }, true
	if res := e.Run(); !res.Complete || len(res.Failed) > 0 {
		t.Fatalf("result %+v", res)
	}
	if len(lines) > 0 {
		t.Fatalf("a quiet file logged %q", lines)
	}
	e.logf("stopping: %s", "the disk is full")
	if len(lines) != 1 || lines[0] != "x.bin: stopping: the disk is full" {
		t.Fatalf("a quiet file's line: %q", lines)
	}
	lines = nil
	e = testEngine(filepath.Join(dir, "loud.bin"), 10, "")
	e.Log = func(s string) { lines = append(lines, s) }
	e.Run()
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "file: x.bin") {
		t.Fatalf("lines %q", lines)
	}
}

// Save (before the file is made, and after a failed SHA-256) writes a checkpoint the next
// run reads back.
func TestSaveReadsBack(t *testing.T) {
	cp := filepath.Join(t.TempDir(), "x.bin.usnfetch")
	b := LoadBitmap(cp, 10, "id")
	b.Mark(4)
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if got := LoadBitmap(cp, 10, "id"); !got.IsDone(4) || got.Done() != 1 {
		t.Fatalf("read back %d done", got.Done())
	}
	if _, err := os.Stat(cp + ".tmp"); err == nil {
		t.Fatal("its temporary file was left behind")
	}
}
