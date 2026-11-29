package app

import (
	"os"
	"path/filepath"
	"testing"
)

// A job's name comes from a catalog title or a request: whatever it says, the job's folder
// is one folder straight inside the download folder.
func TestJobOutDirStaysInside(t *testing.T) {
	root := t.TempDir()
	s := &Settings{CompleteDir: root}
	for _, name := range []string{`..\..\AppData\Roaming\Startup`, "../../etc", "Pack 1/2", "..", ".", `C:\Windows`, `a\b`, "con"} {
		out := JobOutDir(s, name)
		if filepath.Dir(out) != filepath.Clean(root) {
			t.Errorf("%q lands at %q, not in %q", name, out, root)
		}
	}
}

// Every download of one share lands in the same folder: deleting one job with its files
// keeps the folder while another job still downloads to it, and the last one takes it.
func TestDeleteFilesKeepsSharedFolder(t *testing.T) {
	m, err := NewManager(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Store.Close)
	m.Settings.CompleteDir = t.TempDir()
	dir := JobOutDir(m.Settings, "Some Pack")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.bin"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.jobs["j1"] = &Job{ID: "j1", Name: "Some Pack", State: "completed", OutDir: dir}
	m.jobs["j2"] = &Job{ID: "j2", Name: "Some Pack", State: "failed", OutDir: dir}
	if !m.Delete("j1", true) {
		t.Fatal("j1 not deleted")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.bin")); err != nil {
		t.Fatalf("deleting j1 took the folder j2 still uses: %v", err)
	}
	if !m.Delete("j2", true) {
		t.Fatal("j2 not deleted")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the last job's delete left the folder: %v", err)
	}
}
