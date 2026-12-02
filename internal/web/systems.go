package web

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"usnfetch/internal/share"
)

// Picking systems (share.SystemParts): a download of a few of a build's systems, with what
// goes with each (its artwork, videos, manuals, game lists), the emulators picked and the big
// folders kept, and the rest of the build (the front-end itself, BIOS files, themes) as it is.

func (s *Server) systemRoutes() {
	// what can be picked: the systems, the emulators (and which systems use each, when the
	// build's front-end says), big folders that go with no system, and what goes with any pick
	s.api("GET /api/shares/{sid}/systems", func(w http.ResponseWriter, r *http.Request) (any, error) {
		_, ix, err := s.ready(r.PathValue("sid"))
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
		for _, sp := range pt.Systems {
			systems = append(systems, map[string]any{"name": sp.Name, "own": sp.OwnName(), "folder": sp.Folder, "games": sp.Games, "size": sp.Size, "files": sp.Files})
			rest, restFiles = rest-sp.Size, restFiles-sp.Files
		}
		emus := make([]map[string]any, 0, len(pt.Emulators))
		for _, e := range pt.Emulators {
			var used any // nil: not known
			if pt.UsesKnown {
				used = append([]string{}, e.Systems...)
			}
			emus = append(emus, map[string]any{"name": e.Name, "folder": e.Folder, "size": e.Size, "files": e.Files, "systems": used,
				"also": append([]string{}, e.Also...)})
			rest, restFiles = rest-e.Size, restFiles-e.Files
		}
		extras := make([]map[string]any, 0, len(pt.Extras))
		for _, x := range pt.Extras {
			extras = append(extras, map[string]any{"folder": x.Folder, "size": x.Size, "files": x.Files})
			rest, restFiles = rest-x.Size, restFiles-x.Files
		}
		return map[string]any{"systems": systems, "emulators": emus, "emulators_known": pt.UsesKnown, "extras": extras,
			"frontend": pt.Frontend, "emu_dir": pt.EmuDir, "base": pt.Base,
			"rest": rest, "rest_files": restFiles, "size": pt.Size, "files": pt.Files}, nil
	})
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
// (emulator folders) and big folders that go with no system (extras): everything but what
// goes with the others. Nothing comes that wasn't named, but what goes with no system and
// isn't big (the front-end itself, its BIOS files and themes). The folders holding what's
// left out are taken file by file and folder by folder; the rest whole.
func pickSystems(ix *share.Index, read share.ReadFile, systems, emulators, extras []string) (*selection, error) {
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
	out := &selection{label: pickLabel(names)}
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
