package main

import (
	"path/filepath"
	"runtime"
	"testing"
)

// Settings says what chose the data folder: --data, USNFETCH_DATA, or the usual place.
func TestDataFrom(t *testing.T) {
	env, flagDir := t.TempDir(), t.TempDir()
	t.Setenv("USNFETCH_DATA", env)
	if o := parseServe("serve", nil); o.dataFrom != "env" || o.data != env {
		t.Errorf("USNFETCH_DATA: %q from %q", o.data, o.dataFrom)
	}
	if o := parseServe("serve", []string{"--data", flagDir}); o.dataFrom != "flag" || o.data != flagDir {
		t.Errorf("--data: %q from %q", o.data, o.dataFrom)
	}
	// --data naming the folder it would be anyway (an older Start with Windows entry) keeps what chose it
	if o := parseServe("serve", []string{"--data", env}); o.dataFrom != "env" || o.data != env {
		t.Errorf("--data of the same folder: %q from %q", o.data, o.dataFrom)
	}
	t.Setenv("USNFETCH_DATA", "")
	if o := parseServe("serve", nil); o.dataFrom != "default" || filepath.Base(o.data) != "usnfetch" {
		t.Errorf("no setting: %q from %q", o.data, o.dataFrom)
	}
}

// No per-user folder (no LOCALAPPDATA, no HOME): the data stays beside the program, and
// Settings says that's why (not that an older version kept it there).
func TestDataFromNoUserFolder(t *testing.T) {
	t.Setenv("USNFETCH_DATA", "")
	switch runtime.GOOS {
	case "windows":
		t.Setenv("LOCALAPPDATA", "")
	case "darwin":
		t.Skip("macOS always has ~/Library")
	default:
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", "")
	}
	if d, from := defaultDataFrom(); from != "exe" || !samePath(d, exeDir()) {
		t.Errorf("no user folder: %q from %q, want the program's folder from \"exe\"", d, from)
	}
}
