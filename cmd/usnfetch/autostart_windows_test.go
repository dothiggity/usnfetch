package main

import (
	"strings"
	"testing"
)

// The Start with Windows entry passes --data only when it was given: otherwise usnfetch
// finds its folder at sign-in the same way it did here, and Settings says what chose it.
func TestAutostartCommandData(t *testing.T) {
	if c := autostartCommand(serveOpts{data: `C:\d`, dataFrom: "default"}); strings.Contains(c, "--data") {
		t.Errorf("default folder pinned: %s", c)
	}
	if c := autostartCommand(serveOpts{data: `C:\d`, dataFrom: "flag"}); !strings.Contains(c, `--data C:\d`) {
		t.Errorf("--data lost: %s", c)
	}
}
