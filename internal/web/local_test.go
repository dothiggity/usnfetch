package web

import (
	"os"
	"path/filepath"
	"testing"

	"usnfetch/internal/app"
)

// A folder of the share is "on disk" only when all its files are there: some of them is
// "some", with how many; a file still downloading (its checkpoint beside it) isn't counted.
func TestFolderState(t *testing.T) {
	dl := t.TempDir()
	put := func(p string) {
		t.Helper()
		p = filepath.Join(dl, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("roms/snes/a.zip")
	put("roms/snes/b.zip")
	put("roms/snes/images/a.png")
	put("roms/nes/a.zip")
	put("roms/nes/b.zip") // still downloading
	put("roms/nes/b.zip.usnfetch")
	put("roms/nes/c.zip.usnfetch.tmp")
	if err := os.MkdirAll(filepath.Join(dl, "roms", "gb"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	roots := []app.OutputRoot{{Dir: dl, Strip: "Build"}}
	for _, c := range []struct {
		path  string
		count int64
		state string
		files int64
	}{
		{"Build/roms/snes", 3, "ok", 3},
		{"Build/roms/nes", 3, "some", 1},
		{"Build/roms", 9, "some", 4},
		{"Build/roms/gb", 5, "", 0},  // there, but empty
		{"Build/roms/gba", 5, "", 0}, // not there
		{"Build/roms/gb", 0, "ok", 0},
	} {
		st, n, more := s.folderState(roots, c.path, c.count)
		if st != c.state || n != c.files || more {
			t.Errorf("%s of %d: %q, %d (more %v); want %q, %d", c.path, c.count, st, n, more, c.state, c.files)
		}
	}
	// a count that ran out of budget says so: what it found is a floor
	tl := countTree(dl, 3)
	if k := tallyKey(filepath.Join(dl, "roms")); tl.whole[k] {
		t.Errorf("a count stopped early says it saw everything (%d)", tl.files[k])
	}
	if k := tallyKey(dl); !countTree(dl, 1000).whole[k] || countTree(dl, 1000).files[k] != 4 {
		t.Error("a full count isn't whole, or miscounted")
	}
}
