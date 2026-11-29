package app

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A list with nothing in it yet, written <gameList />, gets its entries inside the root (they
// went after it, which no front-end can read).
func TestApplyGameListEmptyRoot(t *testing.T) {
	for _, orig := range []string{"<?xml version=\"1.0\"?>\n<gameList />\n", "<gameList/>", "<gameList version=\"2\" />\n"} {
		f := filepath.Join(t.TempDir(), "gamelist.xml")
		if err := os.WriteFile(f, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		ed := GameListEdit{Kind: "es", File: f, Games: []GameEntry{
			{Key: "./Star Badger (World).zip", Tags: [][2]string{{"path", "./Star Badger (World).zip"}, {"name", "Star Badger"}}},
		}, Needs: []string{"a"}}
		if n, err := ApplyGameList(ed, func(string) bool { return true }); err != nil || n != 1 {
			t.Fatalf("%q: applied %d, %v", orig, n, err)
		}
		got, _ := os.ReadFile(f)
		var doc struct {
			XMLName xml.Name `xml:"gameList"`
			Games   []struct {
				Name string `xml:"name"`
			} `xml:"game"`
		}
		if err := xml.Unmarshal(got, &doc); err != nil || len(doc.Games) != 1 || doc.Games[0].Name != "Star Badger" {
			t.Fatalf("%q became:\n%s\n(%v, %+v)", orig, got, err, doc)
		}
		if strings.Count(string(got), "</gameList>") != 1 {
			t.Errorf("%q: not one end tag:\n%s", orig, got)
		}
	}
}
