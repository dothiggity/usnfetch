package engine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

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
