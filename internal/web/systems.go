package web

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"

	"usnfetch/internal/share"
)

// Picking systems (share.SystemParts): a download of a few of a build's systems, with what
// goes with each (its artwork, videos, manuals, game lists) and the emulators picked, and the
// rest of the build (the front-end itself, BIOS files, themes) as it is.

func (s *Server) systemRoutes() {
	// what can be picked: the systems, the emulators (and which systems use each, when the
	// build says: LaunchBox's Data/Emulators.xml), and what goes with any pick
	s.api("GET /api/shares/{sid}/systems", func(w http.ResponseWriter, r *http.Request) (any, error) {
		_, ix, err := s.ready(r.PathValue("sid"))
		if err != nil {
			return nil, err
		}
		pt, err := ix.SystemParts()
		if err != nil {
			return nil, err
		}
		if pt == nil {
			return map[string]any{"systems": []any{}, "emulators": []any{}}, nil
		}
		uses, known := s.emulatorUses(ix, pt)
		systems := make([]map[string]any, 0, len(pt.Systems))
		rest, restFiles := pt.Size, pt.Files
		for _, sp := range pt.Systems {
			systems = append(systems, map[string]any{"name": sp.Name, "folder": sp.Folder, "games": sp.Games, "size": sp.Size, "files": sp.Files})
			rest, restFiles = rest-sp.Size, restFiles-sp.Files
		}
		emus := make([]map[string]any, 0, len(pt.Emulators))
		for _, e := range pt.Emulators {
			var used any // nil: not known
			if known {
				used = append([]string{}, uses[e.Folder]...)
			}
			emus = append(emus, map[string]any{"name": e.Name, "folder": e.Folder, "size": e.Size, "files": e.Files, "systems": used})
			rest, restFiles = rest-e.Size, restFiles-e.Files
		}
		return map[string]any{"systems": systems, "emulators": emus, "emulators_known": known, "emu_dir": pt.EmuDir, "base": pt.Base,
			"rest": rest, "rest_files": restFiles, "size": pt.Size, "files": pt.Files}, nil
	})
}

// emulatorUses: which systems use each emulator (emulator folder -> system folders), from
// LaunchBox's Data/Emulators.xml; known is false without one (or without the full index to
// read it with). An emulator no platform uses has no systems.
func (s *Server) emulatorUses(ix *share.Index, pt *share.Parts) (map[string][]string, bool) {
	if pt.EmuDir == "" || !ix.HasPool {
		return nil, false
	}
	data, err := s.readShareFile(ix, path.Join(pt.Base, "Data", "Emulators.xml"), 64<<20)
	if err != nil || data == nil {
		return nil, false
	}
	return emulatorUsesIn(pt, data)
}

// emulatorUsesIn: emulatorUses from the Emulators.xml read.
func emulatorUsesIn(pt *share.Parts, data []byte) (map[string][]string, bool) {
	type emulator struct {
		ID              string `xml:"ID"`
		ApplicationPath string `xml:"ApplicationPath"`
	}
	type platform struct {
		Emulator string `xml:"Emulator"`
		Platform string `xml:"Platform"`
	}
	folderOf := map[string]string{} // an emulator's id -> its folder
	usedBy := map[string][]string{} // an emulator's id -> platforms
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "Emulator":
			var e emulator
			if dec.DecodeElement(&e, &se) == nil && e.ID != "" {
				folderOf[e.ID] = emulatorFolder(pt, e.ApplicationPath)
			}
		case "EmulatorPlatform":
			var p platform
			if dec.DecodeElement(&p, &se) == nil && p.Emulator != "" && p.Platform != "" {
				usedBy[p.Emulator] = append(usedBy[p.Emulator], p.Platform)
			}
		}
	}
	if len(folderOf) == 0 {
		return nil, false
	}
	uses := map[string][]string{}
	for id, platforms := range usedBy {
		f := folderOf[id]
		if f == "" {
			continue
		}
		for _, pl := range platforms {
			if sys := systemFor(pt, pl); sys != "" && !contains(uses[f], sys) {
				uses[f] = append(uses[f], sys)
			}
		}
	}
	for f := range uses {
		sort.Strings(uses[f])
	}
	return uses, true
}

// emulatorFolder: the emulator folder a LaunchBox emulator's program is in ("" if none):
// the first folder on its path named like one ("Emulators\RetroArch\retroarch.exe").
func emulatorFolder(pt *share.Parts, appPath string) string {
	for _, seg := range strings.Split(strings.ReplaceAll(appPath, "\\", "/"), "/") {
		for _, e := range pt.Emulators {
			if strings.EqualFold(seg, e.Name) {
				return e.Folder
			}
		}
	}
	return ""
}

// systemFor: the system folder of a LaunchBox platform ("" if the build has none): its folder
// is named for it, or both are names of the same system ("Sega Genesis", "Genesis").
func systemFor(pt *share.Parts, platform string) string {
	for _, sp := range pt.Systems {
		if strings.EqualFold(path.Base(sp.Folder), platform) {
			return sp.Folder
		}
	}
	for _, sp := range pt.Systems {
		if strings.EqualFold(share.SystemName(platform), sp.Name) {
			return sp.Folder
		}
	}
	return ""
}

func contains(l []string, x string) bool {
	for _, y := range l {
		if y == x {
			return true
		}
	}
	return false
}

// pickSystems: the selection of a build's picked systems (system folders) and emulators
// (emulator folders): everything but what goes with the others. The folders holding what's
// left out are taken file by file and folder by folder; the rest whole.
func pickSystems(ix *share.Index, systems, emulators []string) (*selection, error) {
	pt, err := ix.SystemParts()
	if err != nil {
		return nil, err
	}
	if pt == nil {
		return nil, fail(400, "this share has no systems to pick from", "no_systems")
	}
	want, wantEmu := map[string]bool{}, map[string]bool{}
	for _, x := range systems {
		want[x] = true
	}
	for _, x := range emulators {
		wantEmu[x] = true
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
