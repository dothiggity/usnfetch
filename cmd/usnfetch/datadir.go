package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// defaultData is where usnfetch keeps its settings, job state, catalog and share indexes
// when --data isn't given:
//
//  1. $USNFETCH_DATA, when set;
//  2. the program's own folder for a portable copy: a file named "portable" (or portable.txt)
//     next to the program, or settings already there from a version that kept them beside it;
//  3. otherwise a per-user folder that stays put when the program is upgraded or moved:
//     %LOCALAPPDATA%\usnfetch on Windows, ~/Library/Application Support/usnfetch on macOS,
//     $XDG_DATA_HOME/usnfetch (~/.local/share/usnfetch) elsewhere.
func defaultData() string {
	d, _ := defaultDataFrom()
	return d
}

// defaultDataFrom: the same, and what chose it, for Settings to say: "env" (USNFETCH_DATA),
// "portable" (a portable file beside the program), "beside" (settings from an older version
// there), "default" (the per-user folder) or "exe" (beside the program: there is no per-user
// folder). --data, when given, is "flag" (parseServe).
func defaultDataFrom() (string, string) {
	if d := os.Getenv("USNFETCH_DATA"); d != "" {
		return d, "env"
	}
	exe, usual := exeDir(), usualData()
	for _, marker := range []string{"portable", "portable.txt", "usnfetch_gui.json"} {
		if _, err := os.Stat(filepath.Join(exe, marker)); err == nil {
			if marker == "usnfetch_gui.json" {
				if usual != "" && samePath(exe, usual) { // the program kept in the usual folder itself
					return exe, "default"
				}
				return exe, "beside"
			}
			return exe, "portable"
		}
	}
	if usual != "" {
		return usual, "default"
	}
	return exe, "exe"
}

// usualData: the per-user data folder (%LOCALAPPDATA%\usnfetch and the like), "" when there isn't one.
func usualData() string {
	if d := userDataDir(); d != "" {
		return filepath.Join(d, "usnfetch")
	}
	return ""
}

// userDataDir is the per-user folder for application data, or "" when there isn't one.
func userDataDir() string {
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return d
		}
		d, _ := os.UserCacheDir() // %LocalAppData% too, found another way
		return d
	case "darwin":
		d, _ := os.UserConfigDir() // ~/Library/Application Support
		return d
	default:
		if d := os.Getenv("XDG_DATA_HOME"); d != "" && filepath.IsAbs(d) {
			return d
		}
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, ".local", "share")
		}
		return ""
	}
}

// samePath: two absolute paths name the same folder (letter case aside on Windows and macOS).
func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
