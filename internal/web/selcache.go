package web

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"usnfetch/internal/share"
)

// Working out what a request picked of a big build takes seconds (a pick of systems walks the
// folders around them; one copy per game reads every game in them), and a download asks for
// the same pick three times: its plan, what of it is on disk, and queueing it. The last few
// are kept a while, so only the first waits.

const (
	selKeep = 10 * time.Minute
	selMax  = 8
)

type selCache struct {
	mu sync.Mutex
	m  map[string]selEntry
}

type selEntry struct {
	v  any
	at time.Time
}

// remember: work's result for key, worked out again only when it's older than selKeep.
func (c *selCache) remember(key string, work func() (any, error)) (any, error) {
	c.mu.Lock()
	if e, ok := c.m[key]; ok && time.Since(e.at) < selKeep {
		c.mu.Unlock()
		return e.v, nil
	}
	c.mu.Unlock()
	v, err := work()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]selEntry{}
	}
	oldest := ""
	for k, e := range c.m {
		if time.Since(e.at) >= selKeep {
			delete(c.m, k)
		} else if oldest == "" || e.at.Before(c.m[oldest].at) {
			oldest = k
		}
	}
	if len(c.m) >= selMax {
		delete(c.m, oldest)
	}
	c.m[key] = selEntry{v, time.Now()}
	return v, nil
}

// selKey: what a request picked of this index, as a key.
func selKey(ix *share.Index, b map[string]any) string {
	j, _ := json.Marshal([]any{b["systems"], b["emulators"], b["extras"], b["no_games"] == true, b["paths"], b["folders"]})
	return fmt.Sprintf("%p %s %s", ix, ix.Path, j)
}

// picked: resolveSel, kept a while.
func (s *Server) picked(ix *share.Index, b map[string]any) (*selection, error) {
	v, err := s.sels.remember(selKey(ix, b), func() (any, error) { return s.resolveSel(ix, b) })
	if err != nil {
		return nil, err
	}
	return v.(*selection), nil
}

type oneResult struct {
	sel         *selection
	games, left int
}

// pickedOnePerGame: onePerGame of what b picked (sel), kept a while; it goes by the region
// settings too.
func (s *Server) pickedOnePerGame(ix *share.Index, b map[string]any, sel *selection) (*selection, int, int, error) {
	st := s.M.Settings
	key := fmt.Sprintf("%s one %s %v", selKey(ix, b), strings.Join(st.Regions, ","), st.RegionsOnly)
	v, err := s.sels.remember(key, func() (any, error) {
		n, games, left, err := s.onePerGame(ix, sel)
		return oneResult{n, games, left}, err
	})
	if err != nil {
		return nil, 0, 0, err
	}
	r := v.(oneResult)
	return r.sel, r.games, r.left, nil
}
