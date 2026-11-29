package engine

import (
	"errors"
	"os"
	"path/filepath"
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
