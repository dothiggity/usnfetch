package web

import (
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"usnfetch/internal/share"
)

// Picking systems (share.SystemParts): a download of a few of a build's systems, with what
// goes with each (its artwork, videos, manuals, game lists, the BIOS files it uses), the
// emulators picked and the big folders kept, and the rest of the build (the front-end itself,
// themes, BIOS files of no system it can tell) as it is.

func (s *Server) systemRoutes() {
	// what can be picked: the systems, the emulators (and which systems use each, when the
	// build's front-end says), big folders that go with no system, and what goes with any pick
	s.api("GET /api/shares/{sid}/systems", func(w http.ResponseWriter, r *http.Request) (any, error) {
		ss, ix, err := s.ready(r.PathValue("sid"))
		if err != nil {
			return nil, err
		}
		pt, err := ix.SystemParts(s.shareReader(ix))
		if err != nil {
			return nil, err
		}
		if pt == nil {
			return map[string]any{"systems": []any{}, "emulators": []any{}, "extras": []any{}}, nil
		}
		systems := make([]map[string]any, 0, len(pt.Systems))
		rest, restFiles := pt.Size, pt.Files
		roots := s.localRoots(ss, ix)
		for _, sp := range pt.Systems {
			m := map[string]any{"name": sp.Name, "own": sp.OwnName(), "folder": sp.Folder, "games": sp.Games, "size": sp.Size, "files": sp.Files}
			// its games folder in the download folder already, in full or in part (a pick before)
			if d, _ := ix.Dir(sp.Folder); d != nil {
				if st, n, _ := s.folderState(roots, sp.Folder, d.Count); st != "" {
					m["local"], m["local_files"], m["local_of"] = st, n, d.Count
				}
			}
			systems = append(systems, m)
			rest, restFiles = rest-sp.Size, restFiles-sp.Files
		}
		emus := make([]map[string]any, 0, len(pt.Emulators))
		for _, e := range pt.Emulators {
			var used, runs any // nil: not known
			if pt.UsesKnown {
				used, runs = append([]string{}, e.Systems...), append([]string{}, e.Runs...)
			}
			// the art of the platforms whose games are in its folder comes with it (pickSystems)
			art := []map[string]any{}
			for _, n := range e.Also {
				if o := pt.NoGames.Of[strings.ToLower(n)]; o != nil {
					art = append(art, map[string]any{"name": strings.ToLower(n), "size": o.Size, "files": o.Files})
				}
			}
			emus = append(emus, map[string]any{"name": e.Name, "folder": e.Folder, "size": e.Size, "files": e.Files, "systems": used, "runs": runs,
				"also": append([]string{}, e.Also...), "also_art": art})
			rest, restFiles = rest-e.Size, restFiles-e.Files
		}
		extras := make([]map[string]any, 0, len(pt.Extras))
		for _, x := range pt.Extras {
			extras = append(extras, map[string]any{"folder": x.Folder, "size": x.Size, "files": x.Files})
			rest, restFiles = rest-x.Size, restFiles-x.Files
		}
		with := make([]map[string]any, 0, len(pt.ExtraWith)) // what comes with any big folder offered from it
		for _, w := range pt.ExtraWith {
			with = append(with, map[string]any{"folder": w.Folder, "size": w.Size, "files": w.Files})
			rest, restFiles = rest-w.Size, restFiles-w.Files
		}
		var leftOut any // what the front-end keeps for itself: never part of a pick
		if lo := pt.LeftOut; lo.Files > 0 {
			names := make([]string, len(lo.Folders))
			for i, f := range lo.Folders {
				names[i] = strings.TrimPrefix(strings.TrimPrefix(f, pt.Base), "/")
			}
			leftOut = map[string]any{"folders": names, "size": lo.Size, "files": lo.Files}
			rest, restFiles = rest-lo.Size, restFiles-lo.Files
		}
		bios := make([]map[string]any, 0, len(pt.Bios))
		for _, b := range pt.Bios {
			bios = append(bios, map[string]any{"path": b.Path, "folder": b.Folder, "size": b.Size, "files": b.Files, "systems": b.Systems})
			rest, restFiles = rest-b.Size, restFiles-b.Files
		}
		var noGames any // what's named for systems with no games here: a tick of its own
		if ng := pt.NoGames; ng.Files > 0 {
			noGames = map[string]any{"names": ng.Names[:min(len(ng.Names), 8)], "count": len(ng.Names), "size": ng.Size, "files": ng.Files}
			rest, restFiles = rest-ng.Size, restFiles-ng.Files
		}
		free, total := diskSpace(s.M.Settings.CompleteDir)
		return map[string]any{"systems": systems, "emulators": emus, "emulators_known": pt.UsesKnown, "extras": extras, "extra_with": with, "left_out": leftOut,
			"bios": bios, "no_games": noGames,
			"frontend": pt.Frontend, "emu_dir": pt.EmuDir, "base": pt.Base,
			"rest": rest, "rest_files": restFiles, "size": pt.Size, "files": pt.Files, "free": free, "total": total}, nil
	})
}

// warmParts starts working out Pick systems' cut of a build as it opens, in the background, so
// the dialog finds it ready: seconds on a big build (its systems and their games, what goes
// with each, the front-end's settings read from Usenet). A dialog opened before it's done
// waits for it, not for a second go. Only with the full index (the settings can't be read
// from a file list) and only for a build with systems to pick from.
func (s *Server) warmParts(ix *share.Index, info map[string]any) {
	n := 0
	switch v := info["inside"].(type) {
	case []share.System:
		n = len(v)
	case []any:
		n = len(v)
	}
	if !ix.HasPool || n < 2 {
		return
	}
	go func() { _, _ = ix.SystemParts(s.shareReader(ix)) }()
}

// shareReader reads the build's front-end settings for share.SystemParts (none without the
// share's full index: they'd need it downloaded first).
func (s *Server) shareReader(ix *share.Index) share.ReadFile {
	return func(p string, max int64) ([]byte, error) {
		if !ix.HasPool {
			return nil, nil
		}
		return s.readShareFile(ix, p, max)
	}
}

// pickSystems: the selection of a build's picked systems (system folders), emulators
// (emulator folders), big folders that go with no system (extras) and, with noGames, what's
// named for systems with no games here: everything but what goes with the others. Nothing
// comes that wasn't named, but what goes with no system and isn't big (the front-end itself,
// its themes), and the BIOS files of the systems picked (share.BiosPart). The folders
// holding what's left out are taken file by file and folder by folder; the rest whole.
func pickSystems(ix *share.Index, read share.ReadFile, systems, emulators, extras []string, noGames bool) (*selection, error) {
	pt, err := ix.SystemParts(read)
	if err != nil {
		return nil, err
	}
	if pt == nil {
		return nil, fail(400, "this share has no systems to pick from", "no_systems")
	}
	want, wantEmu, wantExtra := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, x := range systems {
		want[x] = true
	}
	for _, x := range emulators {
		wantEmu[x] = true
	}
	for _, x := range extras {
		wantExtra[x] = true
	}
	skipDir, skipFile := map[string]bool{}, map[string]bool{}
	var names []string
	for _, sp := range pt.Systems {
		if want[sp.Folder] {
			names = append(names, sp.Name)
			continue
		}
		for _, f := range sp.Folders {
			skipDir[f] = true
		}
		for _, p := range sp.Paths {
			skipFile[p] = true
		}
	}
	for _, e := range pt.Emulators {
		if !wantEmu[e.Folder] {
			skipDir[e.Folder] = true
		}
	}
	for _, x := range pt.Extras {
		if !wantExtra[x.Folder] {
			skipDir[x.Folder] = true
		}
	}
	for _, w := range pt.ExtraWith { // with any big folder offered from it (TeknoParrot's emulator)
		if slices.ContainsFunc(pt.Extras, func(x share.ExtraPart) bool {
			return wantExtra[x.Folder] && (x.Folder == w.Folder || strings.HasPrefix(x.Folder, w.Folder+"/"))
		}) {
			continue
		}
		for _, f := range w.Dirs {
			skipDir[f] = true
		}
		for _, p := range w.Paths {
			skipFile[p] = true
		}
	}
	for _, f := range pt.LeftOut.Folders {
		skipDir[f] = true
	}
	if !noGames {
		// the art of a platform whose games are in an emulator's folder comes with that emulator
		keep := map[string]bool{}
		for _, e := range pt.Emulators {
			if wantEmu[e.Folder] {
				for _, n := range e.Also {
					keep[strings.ToLower(n)] = true
				}
			}
		}
		for l, o := range pt.NoGames.Of {
			if keep[l] {
				continue
			}
			for _, f := range o.Folders {
				skipDir[f] = true
			}
			for _, p := range o.Paths {
				skipFile[p] = true
			}
		}
	}
	for _, b := range pt.Bios { // BIOS files and folders: with the systems that use them
		if slices.ContainsFunc(b.Systems, func(f string) bool { return want[f] }) {
			continue
		}
		switch {
		case !b.Folder:
			skipFile[b.Path] = true
		case !slices.ContainsFunc(pt.Extras, func(x share.ExtraPart) bool {
			return wantExtra[x.Folder] && (x.Folder == b.Path || strings.HasPrefix(x.Folder, b.Path+"/"))
		}):
			skipDir[b.Path] = true // (not when a big folder in it is ticked: PCSX2's texture packs)
		}
	}
	out := &selection{label: pickLabel(names), sizes: map[string]int64{}}
	// the picked systems' games download first, then what goes with them, then the rest
	var games, with []string
	for _, sp := range pt.Systems {
		if !want[sp.Folder] {
			continue
		}
		games = append(games, sp.Folder+"/")
		for _, f := range sp.Folders {
			if f != sp.Folder {
				with = append(with, f+"/")
			}
		}
		with = append(with, sp.Paths...)
	}
	for _, e := range pt.Emulators {
		if wantEmu[e.Folder] {
			with = append(with, e.Folder+"/")
		}
	}
	for _, b := range pt.Bios {
		switch {
		case !slices.ContainsFunc(b.Systems, func(f string) bool { return want[f] }):
		case b.Folder:
			with = append(with, b.Path+"/")
		default:
			with = append(with, b.Path)
		}
	}
	if len(games) > 0 {
		out.order = [][]string{games, with}
	}
	if len(skipDir) == 0 && len(skipFile) == 0 { // all of it
		out.folders, out.count, out.size = []string{""}, pt.Files, pt.Size
		return out, nil
	}
	held := map[string]bool{} // folders holding something left out
	hold := func(d string) {
		for !held[d] {
			held[d] = true
			if d == "" {
				return
			}
			d = parentOf(d)
		}
	}
	for d := range skipDir {
		hold(parentOf(d))
	}
	for p := range skipFile {
		hold(parentOf(strings.Trim(slash(p), "/")))
	}
	var prefixes []string
	var walk func(p string) error
	walk = func(p string) error {
		d, folders, files, err := ix.ListDir(p, 0, -1, share.SortName)
		if err != nil || d == nil {
			return err
		}
		for _, f := range folders {
			switch {
			case skipDir[f.Path]:
			case held[f.Path]:
				if err := walk(f.Path); err != nil {
					return err
				}
			default:
				out.folders = append(out.folders, f.Path)
				prefixes = append(prefixes, f.Path+"/")
				out.count += f.Count
				out.size += f.Size
			}
		}
		for _, f := range files {
			if !skipFile[f.Path] {
				out.exact = append(out.exact, f.Path)
				out.sizes[f.Path] = f.Size
				out.count++
				out.size += f.Size
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return nil, err
	}
	if out.count == 0 {
		return nil, fail(400, "nothing picked", "empty")
	}
	sort.Strings(out.exact)
	sort.Strings(prefixes)
	sort.Strings(out.folders)
	out.sel = append(append([]string{}, out.exact...), prefixes...)
	return out, nil
}

// pickLabel: picked systems in words, for telling the share's jobs apart.
func pickLabel(names []string) string {
	sort.Strings(names)
	switch n := len(names); {
	case n == 0:
		return "no systems"
	case n <= 3:
		return strings.Join(names, ", ")
	default:
		return fmt.Sprintf("%s, %s and %d more systems", names[0], names[1], n-2)
	}
}

func parentOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}
