package share

import (
	"encoding/base64"
	"testing"
)

// A link has to name its manifest's article: without one there's nothing to open (and
// opening it used to crash), and one with a space, CR or LF in it would add commands on
// the news server.
func TestParseLinkMsgid(t *testing.T) {
	v2 := func(s string) string { return "usn://" + base64.RawURLEncoding.EncodeToString(append([]byte{2}, s...)) }
	for _, link := range []string{"usenet://alt.binaries.test/<>/f1", "usenet://alt.binaries.test/+/f1",
		v2("usenet://g/a@b\r\nQUIT/f1"), v2("usenet://g/a b@c/f1"), v2("usenet://g/a@b>\nPOST/f1")} {
		if l, err := ParseLink(link); err == nil {
			t.Errorf("%q parsed: %+v", link, l)
		}
	}
	l, err := ParseLink("usenet://alt.binaries.test/a@b+<c@d>/f1")
	if err != nil || len(l.ManifestMsgids) != 2 || l.ManifestMsgids[1] != "c@d" {
		t.Fatalf("two copies: %+v, %v", l, err)
	}
}
