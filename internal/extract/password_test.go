package extract

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A password with " in it, or a space and a trailing \, can't be given to 7-Zip or UnRAR on
// a Windows command line (it broke the line, and could add switches). Those go to the tools'
// own password prompt instead; elsewhere the command line takes any password.
func TestHardPasswords(t *testing.T) {
	sz, rar, unrar := Find7z(), findRar(), FindUnrar()
	if sz == "" {
		t.Skip("7-Zip not found")
	}
	make := func(t *testing.T, tool, pw string, args ...string) {
		t.Helper()
		cmd := exec.Command(tool, args...)
		// its own prompt: no command-line quoting to get wrong (on Linux a \r would be part of it)
		end := "\n"
		if runtime.GOOS == "windows" {
			end = "\r\n"
		}
		cmd.Stdin = strings.NewReader(pw + end)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v\n%s", tool, args, err, out)
		}
	}
	for _, pw := range []string{`x"y`, `say "hi" -oX`, `a b\`, `plain`} {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "a.txt"), []byte("hello\n"))
		make(t, sz, pw, "a", "-p", "-mhe=on", filepath.Join(dir, "p.7z"), filepath.Join(dir, "a.txt"))
		os.Remove(filepath.Join(dir, "a.txt"))
		s := classify(dir, "p.7z", newNameIndex([]string{"p.7z"}))
		if _, err := extractSet(s, pw, sz, ""); err != nil {
			t.Errorf("7-Zip, password %q: %v", pw, err)
		} else if got := readFile(t, filepath.Join(dir, "a.txt")); string(got) != "hello\n" {
			t.Errorf("7-Zip, password %q: a.txt %q", pw, got)
		}
		if _, err := os.Stat(filepath.Join(dir, "X")); err == nil {
			t.Errorf("password %q made 7-Zip extract to another folder", pw)
		}
		if rar == "" || unrar == "" {
			continue
		}
		rdir := t.TempDir()
		writeFile(t, filepath.Join(rdir, "a.txt"), []byte("hello\n"))
		make(t, rar, pw, "a", "-hp", "-idq", "-ep", filepath.Join(rdir, "p.rar"), filepath.Join(rdir, "a.txt"))
		os.Remove(filepath.Join(rdir, "a.txt"))
		s = classify(rdir, "p.rar", newNameIndex([]string{"p.rar"}))
		if _, err := extractSet(s, pw, sz, unrar); err != nil {
			t.Errorf("UnRAR, password %q: %v", pw, err)
		} else if got := readFile(t, filepath.Join(rdir, "a.txt")); string(got) != "hello\n" {
			t.Errorf("UnRAR, password %q: a.txt %q", pw, got)
		}
	}
}
