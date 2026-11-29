package nntp

import "testing"

// Message-IDs come from share links and indexes: one that would end the command early, and
// start another on the account, is never sent.
func TestMsgidArg(t *testing.T) {
	for in, want := range map[string]string{"a@b": "<a@b>", "<a@b>": "<a@b>", "part1of9.x$y@news.example": "<part1of9.x$y@news.example>"} {
		if got, ok := msgidArg(in); !ok || got != want {
			t.Errorf("%q: %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "<>", "a@b>\r\nPOST", "a@b\nQUIT", "a b@c", "a@b\x00", "a<b@c", "a@b\x7f", "a@b\tc"} {
		if got, ok := msgidArg(in); ok {
			t.Errorf("%q passed as %q", in, got)
		}
	}
}
