package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// A settings file cut short (a power cut while saving) loads the copy from the save before
// it, and the damaged one is kept; saves at the same moment don't trip over each other.
func TestSettingsFileSurvives(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usnfetch_gui.json")
	s, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	s.CompleteDir = `D:\first`
	if err := SaveSettings(s, path); err != nil {
		t.Fatal(err)
	}
	s.CompleteDir = `D:\second`
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- SaveSettings(s, path) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("saves at once: %v", err)
		}
	}
	if left, _ := filepath.Glob(path + ".*.tmp"); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
	raw, _ := os.ReadFile(path)
	if err := os.WriteFile(path, raw[:len(raw)/2], 0o600); err != nil { // cut short
		t.Fatal(err)
	}
	got, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.CompleteDir != `D:\second` || !strings.Contains(got.Recovered, ".bak") {
		t.Fatalf("after a damaged file: complete_dir %q, recovered %q", got.CompleteDir, got.Recovered)
	}
	if _, err := os.Stat(path + ".damaged"); err != nil {
		t.Errorf("the damaged file wasn't kept: %v", err)
	}
	// nothing to fall back on: the defaults, and it says so
	os.Remove(path + ".bak")
	os.WriteFile(path, []byte("{"), 0o600)
	if got, err = LoadSettings(path); err != nil || got.CompleteDir == `D:\second` || !strings.Contains(got.Recovered, "default") {
		t.Fatalf("no good copy: %v, complete_dir %q, recovered %q", err, got.CompleteDir, got.Recovered)
	}
}
