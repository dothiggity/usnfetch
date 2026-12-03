package web

import (
	"sort"
	"strings"

	"usnfetch/internal/share"
)

// One copy per game (share.OnePerGame): a selection that takes whole system folders can be
// narrowed to each game's best release, by the regions Settings prefers.

// systemsIn: the build's system folders that a selection takes whole.
func systemsIn(ix *share.Index, sel *selection) ([]share.System, error) {
	systems, err := ix.Inside()
	if err != nil {
		return nil, err
	}
	var out []share.System
	for _, sy := range systems {
		for _, f := range sel.folders {
			if f == "" || sy.Folder == f || strings.HasPrefix(sy.Folder, f+"/") {
				out = append(out, sy)
				break
			}
		}
	}
	return out, nil
}

// onePerGame narrows sel: each system folder it takes whole becomes the files of each game's
// best release, and what in it isn't a game (artwork, game lists); the rest of it (other
// folders, single files, what's beside the system folders) stays as it was. games: how many
// games, left: the files left out.
func (s *Server) onePerGame(ix *share.Index, sel *selection) (out *selection, games, left int, err error) {
	systems, err := systemsIn(ix, sel)
	if err != nil || len(systems) == 0 {
		return sel, 0, 0, err
	}
	prefer := s.M.Settings.Regions
	out = &selection{}
	exact := map[string]string{} // with / -> as the share names it
	var prefixes []string
	covered := map[string]bool{} // system folders now taken game by game
	for _, sy := range systems {
		keep, l, err := ix.OnePerGame(sy.Folder, prefer, s.M.Settings.RegionsOnly)
		if err != nil {
			return nil, 0, 0, err
		}
		covered[sy.Folder] = true
		left += l
		seen := map[string]bool{}
		for _, g := range keep {
			if k := strings.ToLower(share.TitleKey(share.GameTitle(g.Name))); share.IsGame(g.Name, g.Folder) && !seen[k] { // (its artwork and game list come too)
				seen[k] = true
				games++
			}
			if g.Folder {
				prefixes = append(prefixes, slash(g.Path)+"/")
				out.folders = append(out.folders, slash(g.Path))
				out.count += g.Count
			} else {
				exact[slash(g.Path)] = g.Path
				out.count++
			}
			out.size += g.Size
		}
	}
	// what else was selected: folders that aren't (or don't hold) a system folder taken above,
	// and what's beside the system folders in one that holds them (the whole build: the
	// front-end, its emulators, BIOS files)
	holds := func(f string) bool {
		for c := range covered {
			if f == "" || strings.HasPrefix(c, f+"/") {
				return true
			}
		}
		return false
	}
	var besides func(f string) error
	besides = func(f string) error {
		_, folders, files, err := ix.ListDir(f, 0, -1, share.SortName)
		if err != nil {
			return err
		}
		for _, d := range folders {
			switch {
			case covered[d.Path]:
			case holds(d.Path):
				if err := besides(d.Path); err != nil {
					return err
				}
			default:
				prefixes = append(prefixes, d.Path+"/")
				out.folders = append(out.folders, d.Path)
				out.count += d.Count
				out.size += d.Size
			}
		}
		for _, fe := range files {
			if _, have := exact[slash(fe.Path)]; !have {
				exact[slash(fe.Path)] = fe.Path
				out.count++
				out.size += fe.Size
			}
		}
		return nil
	}
	for _, f := range sel.folders {
		if covered[f] {
			continue
		}
		if holds(f) {
			if err := besides(f); err != nil {
				return nil, 0, 0, err
			}
			continue
		}
		if d, _ := ix.Dir(f); d != nil {
			prefixes = append(prefixes, d.Path+"/")
			out.folders = append(out.folders, d.Path)
			out.count += d.Count
			out.size += d.Size
		}
	}
	for _, p := range sel.exact {
		if _, have := exact[slash(p)]; !have {
			exact[slash(p)] = p
			if fe, _ := ix.FileByPath(p); fe != nil {
				out.count++
				out.size += fe.Size
			}
		}
	}
	for _, p := range exact {
		out.exact = append(out.exact, p)
	}
	sort.Strings(out.exact)
	sort.Strings(prefixes)
	sort.Strings(out.folders)
	out.sel = append(append([]string{}, out.exact...), prefixes...)
	if out.count == 0 {
		return nil, 0, 0, fail(400, "no games in that", "empty")
	}
	return out, games, left, nil
}
