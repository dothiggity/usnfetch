package main

import (
	"strings"
	"testing"
)

// The Start with Windows entry passes --data only when it was given (or set by
// USNFETCH_DATA): otherwise usnfetch finds its folder at sign-in the same way it did here,
// and Settings says what chose it.
func TestAutostartCommandData(t *testing.T) {
	if c := autostartCommand(serveOpts{data: `C:\d`, dataFrom: "default"}); strings.Contains(c, "--data") {
		t.Errorf("default folder pinned: %s", c)
	}
	for _, from := range []string{"flag", "env"} { // USNFETCH_DATA may not be set at sign-in
		if c := autostartCommand(serveOpts{data: `C:\d`, dataFrom: from}); !strings.Contains(c, `--data C:\d`) {
			t.Errorf("%s: --data lost: %s", from, c)
		}
	}
}
