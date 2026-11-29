package engine

import (
	"bufio"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"usnfetch/internal/nntp"
)

// fakeNewsOne: a news server that serves one connection at a time and turns any other one
// away, after delay (a provider answering slowly that its connections are all in use).
func fakeNewsOne(t *testing.T, has map[string]bool, delay time.Duration) *nntp.Account {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var open atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if open.Add(1) > 1 {
					defer open.Add(-1)
					time.Sleep(delay)
					c.Write([]byte("502 too many connections\r\n"))
					return
				}
				defer open.Add(-1)
				r := bufio.NewReader(c)
				c.Write([]byte("200 fake news\r\n"))
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					cmd, arg, _ := strings.Cut(strings.TrimSpace(line), " ")
					switch strings.ToUpper(cmd) {
					case "STAT":
						if has[strings.Trim(arg, "<>")] {
							c.Write([]byte("223 0 " + arg + "\r\n"))
						} else {
							c.Write([]byte("430 no such article\r\n"))
						}
					case "QUIT":
						c.Write([]byte("205 bye\r\n"))
						return
					default:
						c.Write([]byte("500 what?\r\n"))
					}
				}
			}()
		}
	}()
	return &nntp.Account{Name: "one", Server: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Connections: 4}
}

// A connection turned away after the others have answered doesn't make their answers
// unknown: a link they found gone stays gone.
func TestCheckLinksLateRefusal(t *testing.T) {
	a := fakeNewsOne(t, map[string]bool{"a@x": true}, 300*time.Millisecond)
	accts, err := NewAccountSet([]*nntp.Account{a})
	if err != nil {
		t.Fatal(err)
	}
	res := CheckLinks(map[string][]string{"a": {"a@x"}, "d": {"d@x"}, "e": {"e@x"}}, accts, 4, nil)
	for k, want := range map[string]bool{"a": true, "d": false, "e": false} {
		if r := res[k]; r.Found != want || r.Err != nil {
			t.Errorf("%s: found %v err %v, want found %v and no error", k, r.Found, r.Err, want)
		}
	}
}
