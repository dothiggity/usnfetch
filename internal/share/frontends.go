package share

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"path"
	"strings"
	"sync"
	"sync/atomic"
)

// The front-ends a build can be laid out for (Parts.Frontend), and what their own settings
// say about it: other names for its systems, and which emulators each system uses.
const (
	LaunchBox = "LaunchBox"
	RetroBat  = "RetroBat"
	HyperSpin = "HyperSpin"
	Batocera  = "Batocera"
)

// frontend: the front-end the build's games are laid out for and its folder: the nearest
// folder at or above them (gamesAt) with its program or settings in it. Without one, the
// folder holding the games folder.
func (ix *Index) frontend(dirs []tdir, kids map[int64][]int, at map[string]int, gamesAt string) (kind, base string) {
	sub := func(i int, name string) int { // folder i's subfolder of that name, -1 if none
		if i < 0 {
			return -1
		}
		for _, k := range kids[dirs[i].did] {
			if strings.EqualFold(dirs[k].name, name) {
				return k
			}
		}
		return -1
	}
	has := func(i int, names ...string) bool { // folder i has a file of one of those names
		if i < 0 {
			return false
		}
		args := []any{dirs[i].did}
		for _, n := range names {
			args = append(args, strings.ToLower(n))
		}
		var n int
		_ = ix.db.QueryRow("SELECT count(*) FROM dir_files WHERE did = ? AND lower(name) IN ("+marks(len(names))+")", args...).Scan(&n)
		return n > 0
	}
	for p := gamesAt; ; p = parentOf(p) {
		if i, ok := at[p]; ok {
			data := sub(i, "Data")
			switch {
			case has(i, "LaunchBox.exe", "BigBox.exe") || has(data, "Platforms.xml") && has(data, "Emulators.xml"):
				return LaunchBox, p
			case has(i, "retrobat.exe", "retrobat.ini"):
				return RetroBat, p
			case has(i, "HyperSpin.exe") || sub(sub(i, "Databases"), "Main Menu") >= 0:
				return HyperSpin, p
			case has(sub(i, "system"), "batocera.conf") || has(i, "batocera-boot.conf"):
				return Batocera, p
			}
		}
		if p == "" {
			break
		}
	}
	if gamesAt == "" {
		return "", ""
	}
	return "", parentOf(gamesAt)
}

// feInfo: what a front-end's settings say.
type feInfo struct {
	aliases map[string]string   // another name for a system -> its games folder
	uses    map[string][]string // an emulator's folder -> the games folders of the systems that use it; nil: not known
	also    map[string][]string // an emulator's folder -> what else uses it, by the front-end's names for them
	whole   bool                // every file there was read (none failed)
}

// frontendInfo reads the front-end's settings: LaunchBox's Data/Platforms.xml (names of
// platforms whose games folder is named otherwise) and Data/Emulators.xml; RetroBat's
// es_systems.cfg; RocketLauncher's Emulators.ini files for HyperSpin. Batocera's emulators
// are part of it, not the build.
func frontendInfo(pt *Parts, at map[string]int, read ReadFile) feInfo {
	var failed atomic.Bool
	get := func(p string, max int64) []byte {
		if read == nil {
			return nil
		}
		b, err := read(p, max)
		if err != nil {
			failed.Store(true)
		}
		return b
	}
	var fe feInfo
	switch pt.Frontend {
	case LaunchBox:
		if b := get(path.Join(pt.Base, "Data", "Platforms.xml"), 64<<20); b != nil {
			fe.aliases = launchBoxAliases(pt, b)
		}
		if len(pt.Emulators) > 0 {
			if b := get(path.Join(pt.Base, "Data", "Emulators.xml"), 64<<20); b != nil {
				fe.uses, fe.also = launchBoxUses(pt, fe.aliases, b)
			}
		}
	case RetroBat:
		if len(pt.Emulators) > 0 {
			for _, p := range []string{"emulationstation/.emulationstation/es_systems.cfg", "system/templates/emulationstation/es_systems.cfg"} {
				if b := get(path.Join(pt.Base, p), 16<<20); b != nil {
					fe.uses = retroBatUses(pt, b)
					break
				}
			}
		}
	case HyperSpin:
		if len(pt.Emulators) > 0 {
			fe.uses = hyperSpinUses(pt, at, get)
		}
	}
	fe.whole = !failed.Load()
	return fe
}

// winPath: a path from a front-end's settings, relative to its folder, as the share names
// it ("" for one elsewhere: "D:\Games\...").
func winPath(base, p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if p == "" || strings.Contains(p, ":") || strings.HasPrefix(p, "/") {
		return ""
	}
	if j := path.Join(base, p); j != "." && !strings.HasPrefix(j, "..") {
		return j
	}
	return ""
}

// systemFor: the system (its games folder) a front-end calls by that name: another name the
// front-end gives it, its folder's name, or a name of the same system ("Sega Genesis", "Genesis").
func systemFor(pt *Parts, aliases map[string]string, name string) string {
	for a, f := range aliases {
		if strings.EqualFold(a, name) {
			return f
		}
	}
	for _, sp := range pt.Systems {
		if strings.EqualFold(path.Base(homeOf(sp.System)), name) {
			return sp.Folder
		}
	}
	for _, sp := range pt.Systems {
		if strings.EqualFold(SystemName(name), sp.Name) {
			return sp.Folder
		}
	}
	return ""
}

// emulatorFolder: the emulator folder a program path is in ("" if none): the first folder on
// it named like one ("..\Emulators\RetroArch\retroarch.exe").
func emulatorFolder(pt *Parts, appPath string) string {
	for _, seg := range strings.Split(strings.ReplaceAll(appPath, "\\", "/"), "/") {
		for _, e := range pt.Emulators {
			if strings.EqualFold(seg, e.Name) {
				return e.Folder
			}
		}
	}
	return ""
}

func addUse(uses map[string][]string, emu, sys string) {
	if emu == "" || sys == "" {
		return
	}
	for _, s := range uses[emu] {
		if s == sys {
			return
		}
	}
	uses[emu] = append(uses[emu], sys)
}

// launchBoxAliases: platforms whose games folder (Data/Platforms.xml) is one of the build's
// systems but named otherwise: "Arcade (MAME)", its games in Games\Arcade. Its artwork,
// videos and manuals are in folders named for the platform.
func launchBoxAliases(pt *Parts, data []byte) map[string]string {
	type platform struct {
		Name   string `xml:"Name"`
		Folder string `xml:"Folder"`
	}
	out := map[string]string{}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "Platform" {
			var p platform
			if dec.DecodeElement(&p, &se) != nil || p.Name == "" {
				continue
			}
			if f := winPath(pt.Base, p.Folder); f != "" {
				for _, sp := range pt.Systems {
					if strings.EqualFold(sp.Folder, f) && !strings.EqualFold(path.Base(sp.Folder), p.Name) {
						out[p.Name] = sp.Folder
					}
				}
			}
		}
	}
	return out
}

// launchBoxUses: which systems use each emulator, from LaunchBox's Data/Emulators.xml (nil
// if it lists none), and the platforms that aren't the build's systems using it, by name: a
// platform whose games are in the emulator's folder ("Games are in Emulators ROM folder").
// An emulator no platform uses has neither.
func launchBoxUses(pt *Parts, aliases map[string]string, data []byte) (uses, also map[string][]string) {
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
		return nil, nil
	}
	uses, also = map[string][]string{}, map[string][]string{}
	for id, platforms := range usedBy {
		for _, pl := range platforms {
			if sys := systemFor(pt, aliases, pl); sys != "" {
				addUse(uses, folderOf[id], sys)
			} else {
				addUse(also, folderOf[id], pl)
			}
		}
	}
	return uses, also
}

// esEmulator: RetroBat's names for emulators whose folder is named otherwise.
var esEmulator = map[string]string{"libretro": "retroarch", "mame64": "mame", "cxbx": "cxbx-reloaded", "dolphin": "dolphin-emu"}

// retroBatUses: which systems use each emulator, from RetroBat's es_systems.cfg (nil if it
// lists no systems): each system's emulators by name, the emulator folder named so (or as
// esEmulator says, or the name and a dash: "dolphin-emu").
func retroBatUses(pt *Parts, data []byte) map[string][]string {
	type system struct {
		Name      string `xml:"name"`
		Path      string `xml:"path"`
		Emulators []struct {
			Name string `xml:"name,attr"`
		} `xml:"emulators>emulator"`
	}
	named := func(name string) string {
		n := strings.ToLower(name)
		for _, try := range []string{n, esEmulator[n]} {
			for _, e := range pt.Emulators {
				if try != "" && strings.ToLower(e.Name) == try {
					return e.Folder
				}
			}
		}
		for _, e := range pt.Emulators {
			if strings.HasPrefix(strings.ToLower(e.Name), n+"-") {
				return e.Folder
			}
		}
		return ""
	}
	var uses map[string][]string
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "system" {
			continue
		}
		var s system
		if dec.DecodeElement(&s, &se) != nil || s.Name == "" {
			continue
		}
		if uses == nil {
			uses = map[string][]string{}
		}
		sys := ""
		if p := path.Base(strings.ReplaceAll(strings.TrimSpace(s.Path), "\\", "/")); p != "" && p != "." {
			sys = systemFor(pt, nil, p)
		}
		if sys == "" {
			sys = systemFor(pt, nil, s.Name)
		}
		for _, e := range s.Emulators {
			addUse(uses, named(e.Name), sys)
		}
	}
	return uses
}

// hyperSpinUses: which systems use each emulator, from RocketLauncher's settings: a system's
// Emulators.ini names its default emulator and any of its own, each found by its Emu_Path
// there or in Global Emulators.ini. nil without RocketLauncher's settings.
func hyperSpinUses(pt *Parts, at map[string]int, get func(string, int64) []byte) map[string][]string {
	settings := ""
	for _, p := range []string{path.Join(pt.Base, "RocketLauncher", "Settings"), path.Join(parentOf(pt.Base), "RocketLauncher", "Settings")} {
		if _, ok := at[p]; ok {
			settings = p
			break
		}
	}
	if settings == "" {
		return nil
	}
	global := iniSections(get(path.Join(settings, "Global Emulators.ini"), 4<<20))
	own := make([]map[string]map[string]string, len(pt.Systems))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, sp := range pt.Systems {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			own[i] = iniSections(get(path.Join(settings, path.Base(homeOf(sp.System)), "Emulators.ini"), 4<<20))
		}()
	}
	wg.Wait()
	if global == nil && !anyMap(own) {
		return nil
	}
	uses := map[string][]string{}
	for i, secs := range own {
		names := map[string]bool{}
		if d := secs["roms"]["default_emulator"]; d != "" {
			names[strings.ToLower(d)] = true
		}
		for s := range secs {
			if s != "roms" && s != "" {
				names[s] = true
			}
		}
		for n := range names {
			p := secs[n]["emu_path"]
			if p == "" {
				p = global[n]["emu_path"]
			}
			f := emulatorFolder(pt, p)
			if f == "" {
				f = emulatorFolder(pt, n)
			}
			addUse(uses, f, pt.Systems[i].Folder)
		}
	}
	return uses
}

func anyMap(ms []map[string]map[string]string) bool {
	for _, m := range ms {
		if m != nil {
			return true
		}
	}
	return false
}

// iniSections: an .ini file's settings, section -> key -> value, names in lower case; nil
// for no file.
func iniSections(data []byte) map[string]map[string]string {
	if data == nil {
		return nil
	}
	out := map[string]map[string]string{}
	sec := ""
	sc := bufio.NewScanner(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		switch {
		case l == "" || l[0] == ';' || l[0] == '#':
		case l[0] == '[' && strings.HasSuffix(l, "]"):
			sec = strings.ToLower(strings.TrimSpace(l[1 : len(l)-1]))
		default:
			if k, v, ok := strings.Cut(l, "="); ok {
				if out[sec] == nil {
					out[sec] = map[string]string{}
				}
				out[sec][strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
			}
		}
	}
	return out
}
