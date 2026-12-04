package share

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"path"
	"slices"
	"sort"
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
	more    []System            // systems the folders alone don't show (no game counts yet)
	uses    map[string][]string // an emulator's folder -> the games folders of the systems that use it; nil: not known
	runs    map[string][]string // an emulator's folder -> the games folders of the systems it's the default of
	also    map[string][]string // an emulator's folder -> what else uses it, by the front-end's names for them
	names   []string            // every system it lists, with games here or not (HyperSpin's databases, es_systems.cfg)
	whole   bool                // every file there was read (none failed)
}

// frontendInfo reads the front-end's settings: LaunchBox's Data/Platforms.xml (names of
// platforms whose games folder is named otherwise) and Data/Emulators.xml; RetroBat's
// es_systems.cfg; RocketLauncher's Emulators.ini files for HyperSpin. Batocera's emulators
// are part of it, not the build.
func frontendInfo(pt *Parts, t tree, read ReadFile) feInfo {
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
			fe.aliases, fe.names = launchBoxPlatforms(pt, b)
		}
		if len(pt.Emulators) > 0 {
			if b := get(path.Join(pt.Base, "Data", "Emulators.xml"), 64<<20); b != nil {
				fe.uses, fe.also, fe.runs = launchBoxUses(pt, fe.aliases, b)
			}
		}
	case RetroBat:
		for _, p := range []string{"emulationstation/.emulationstation/es_systems.cfg", "system/templates/emulationstation/es_systems.cfg"} {
			if b := get(path.Join(pt.Base, p), 16<<20); b != nil {
				fe.names = esSystemNames(b)
				if len(pt.Emulators) > 0 {
					fe.uses, fe.runs = retroBatUses(pt, b)
				}
				break
			}
		}
	case HyperSpin:
		fe.aliases, fe.more, fe.uses, fe.runs = hyperSpinSettings(pt, t, get)
		// a menu for each system it has, with games here or not, and media for each (some of
		// menus taken out since); not HyperSpin's own
		for _, p := range []string{"Databases", "Media"} {
			if db, ok := t.find(path.Join(pt.Base, p)); ok {
				for _, d := range t.children(db) {
					if !hyperSpinOwn[strings.ToLower(d.name)] {
						fe.names = append(fe.names, d.name)
					}
				}
			}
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

// launchBoxPlatforms reads Data/Platforms.xml: every platform's name (names), and those whose
// games folder is one of the build's systems but named otherwise (aliases: "Arcade (MAME)",
// its games in Games\Arcade). A platform's artwork, videos and manuals are in folders named
// for it; one with no games here has them all the same.
func launchBoxPlatforms(pt *Parts, data []byte) (aliases map[string]string, names []string) {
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
			names = append(names, p.Name)
			f := winPath(pt.Base, p.Folder)
			if f == "" { // a whole path, from the computer it was set up on: the end of it ("D:\LaunchBox\Games\NES")
				f = endsLike(pt, p.Folder)
			}
			if f != "" {
				for _, sp := range pt.Systems {
					if strings.EqualFold(sp.Folder, f) && !strings.EqualFold(path.Base(sp.Folder), p.Name) {
						out[p.Name] = sp.Folder
					}
				}
			}
		}
	}
	return out, names
}

// endsLike: the system whose games folder a whole path ends with, as it is in the front-end's
// folder ("Games/NES" for "D:\LaunchBox\Games\NES"); "" if none.
func endsLike(pt *Parts, p string) string {
	p = strings.ToLower(strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"), "/"))
	if p == "" {
		return ""
	}
	for _, sp := range pt.Systems {
		rel := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(sp.Folder, pt.Base), "/"))
		if rel != "" && strings.HasSuffix(p, "/"+rel) {
			return sp.Folder
		}
	}
	return ""
}

// launchBoxUses: which systems use each emulator, from LaunchBox's Data/Emulators.xml (nil
// if it lists none), and the platforms that aren't the build's systems using it, by name: a
// platform whose games are in the emulator's folder ("Games are in Emulators ROM folder").
// An emulator no platform uses has neither. runs: the systems it's the default emulator of.
func launchBoxUses(pt *Parts, aliases map[string]string, data []byte) (uses, also, runs map[string][]string) {
	type emulator struct {
		ID              string `xml:"ID"`
		ApplicationPath string `xml:"ApplicationPath"`
	}
	type platform struct {
		Emulator string `xml:"Emulator"`
		Platform string `xml:"Platform"`
		Default  string `xml:"Default"`
	}
	folderOf := map[string]string{}    // an emulator's id -> its folder
	usedBy := map[string][]string{}    // an emulator's id -> platforms
	defaultOf := map[string][]string{} // an emulator's id -> the platforms it's the default of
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
				if strings.EqualFold(strings.TrimSpace(p.Default), "true") {
					defaultOf[p.Emulator] = append(defaultOf[p.Emulator], p.Platform)
				}
			}
		}
	}
	if len(folderOf) == 0 {
		return nil, nil, nil
	}
	uses, also, runs = map[string][]string{}, map[string][]string{}, map[string][]string{}
	for id, platforms := range usedBy {
		for _, pl := range platforms {
			if sys := systemFor(pt, aliases, pl); sys != "" {
				addUse(uses, folderOf[id], sys)
			} else {
				addUse(also, folderOf[id], pl)
			}
		}
	}
	for id, platforms := range defaultOf {
		for _, pl := range platforms {
			addUse(runs, folderOf[id], systemFor(pt, aliases, pl))
		}
	}
	return uses, also, runs
}

// esEmulator: RetroBat's names for emulators whose folder is named otherwise.
var esEmulator = map[string]string{"libretro": "retroarch", "mame64": "mame", "cxbx": "cxbx-reloaded", "dolphin": "dolphin-emu"}

// retroBatUses: which systems use each emulator, from RetroBat's es_systems.cfg (nil if it
// lists no systems): each system's emulators by name, the emulator folder named so (or as
// esEmulator says, or the name and a dash: "dolphin-emu"). runs: each system's default, the
// first of its emulators the build has.
func retroBatUses(pt *Parts, data []byte) (uses, runs map[string][]string) {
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
			uses, runs = map[string][]string{}, map[string][]string{}
		}
		sys := ""
		if p := path.Base(strings.ReplaceAll(strings.TrimSpace(s.Path), "\\", "/")); p != "" && p != "." {
			sys = systemFor(pt, nil, p)
		}
		if sys == "" {
			sys = systemFor(pt, nil, s.Name)
		}
		first := true
		for _, e := range s.Emulators {
			f := named(e.Name)
			addUse(uses, f, sys)
			if f != "" && first {
				addUse(runs, f, sys)
				first = false
			}
		}
	}
	return uses, runs
}

// hyperSpinOwn: names of HyperSpin's own folders (its media types, its main menu), never a
// menu's, wherever one is (a stray Media/Video).
var hyperSpinOwn = map[string]bool{"frontend": true, "main menu": true, "media": true, "_default": true, "default": true,
	"images": true, "video": true, "videos": true, "themes": true, "sound": true, "sounds": true, "wheel": true, "artwork1": true,
	"artwork2": true, "artwork3": true, "artwork4": true, "backgrounds": true, "letters": true, "special": true, "genre": true,
	"other": true, "pointer": true, "databases": true, "settings": true}

// esSystemNames: the systems an es_systems.cfg lists, by their short names ("snes", "3ds").
func esSystemNames(data []byte) []string {
	var out []string
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	depth, inSystem := 0, 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch {
			case t.Name.Local == "system":
				inSystem = depth
			case t.Name.Local == "name" && inSystem > 0 && depth == inSystem+1:
				var n string
				if dec.DecodeElement(&n, &t) == nil && strings.TrimSpace(n) != "" {
					out = append(out, strings.TrimSpace(n))
				}
				depth--
			}
		case xml.EndElement:
			if depth == inSystem {
				inSystem = 0
			}
			depth--
		}
	}
}

// hyperSpinSettings: what RocketLauncher's settings say of a HyperSpin build's systems (all
// nil without them). Each system HyperSpin lists (Databases) has a folder there, found in any
// case (Settings/MAME for Arcade/Mame), whose Emulators.ini names:
//   - its default emulator (runs) and any of its own, each found by its Emu_Path there or in
//     Global Emulators.ini (uses);
//   - where its games are (Rom_Path, from RocketLauncher's folder; several split by |). A
//     system whose games are all one other's is another name for it (aliases: "Capcom
//     Classics", a wheel of MAME's games). One whose games are in a single folder of no
//     system that holds none, and isn't the emulators' or in the folders of every system's
//     media and settings (a wheel of videos in Media), is a system the folders alone don't
//     show (more: Windows 3.x games in Win3xO, Taito Type X's in RocketLauncher).
func hyperSpinSettings(pt *Parts, t tree, get func(string, int64) []byte) (aliases map[string]string, more []System, uses, runs map[string][]string) {
	var rl, settings string // RocketLauncher's folder, its settings
	for _, p := range []string{path.Join(pt.Base, "RocketLauncher"), path.Join(parentOf(pt.Base), "RocketLauncher")} {
		if s, ok := t.find(path.Join(p, "Settings")); ok {
			rl, settings = parentOf(s), s
			break
		}
	}
	if settings == "" {
		return nil, nil, nil, nil
	}
	folderOf := map[string]string{} // a system's name, lower case -> its folder in the settings
	for _, d := range t.children(settings) {
		folderOf[strings.ToLower(d.name)] = d.path
	}
	sysOf := map[string]string{} // a system's name, lower case -> its games folder
	for _, sp := range pt.Systems {
		for _, n := range []string{sp.Alias, path.Base(homeOf(sp.System))} {
			if _, taken := sysOf[strings.ToLower(n)]; n != "" && !taken {
				sysOf[strings.ToLower(n)] = sp.Folder
			}
		}
	}
	// the systems HyperSpin lists, and the build's (when they're named otherwise)
	var names []string
	seen := map[string]bool{}
	add := func(n string) {
		if l := strings.ToLower(n); folderOf[l] != "" && !seen[l] && l != "main menu" {
			names, seen[l] = append(names, n), true
		}
	}
	if db, ok := t.find(path.Join(pt.Base, "Databases")); ok {
		for _, d := range t.children(db) {
			add(d.name)
		}
	}
	for n := range sysOf {
		add(path.Base(folderOf[n]))
	}
	sort.Strings(names)
	global := iniSections(get(path.Join(settings, "Global Emulators.ini"), 4<<20))
	own := make([]map[string]map[string]string, len(names))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			own[i] = iniSections(get(path.Join(folderOf[strings.ToLower(n)], "Emulators.ini"), 4<<20))
		}()
	}
	wg.Wait()
	if global == nil && !anyMap(own) {
		return nil, nil, nil, nil
	}

	// where each one's games are: a system's (by its name, or where they are), or a system of its own
	homeIn := func(p string) string { // the games folder of the system p is in, "" if none
		for _, sp := range pt.Systems {
			if within(p, homeOf(sp.System)) {
				return sp.Folder
			}
		}
		for _, sy := range more {
			if within(p, homeOf(sy)) {
				return sy.Folder
			}
		}
		return ""
	}
	holds := func(p string) bool { // folder p holds a system's, the emulators or RocketLauncher's settings
		for _, sp := range pt.Systems {
			if within(homeOf(sp.System), p) {
				return true
			}
		}
		for _, sy := range more {
			if within(homeOf(sy), p) {
				return true
			}
		}
		return pt.EmuDir != "" && within(pt.EmuDir, p) || within(settings, p)
	}
	var apart []string // the emulators, and the folders of every system's media and settings: no system's games
	for _, p := range []string{pt.EmuDir, path.Join(pt.Base, "Media"), path.Join(pt.Base, "Databases"), path.Join(rl, "Media"), settings} {
		if p == "" { // no emulators folder: not the whole share
			continue
		}
		if f, ok := t.find(p); ok {
			apart = append(apart, f)
		}
	}
	aliases = map[string]string{}
	gamesOf := make([]string, len(names)) // the games folder of the system each one is
	wheel := make([]bool, len(names))     // another name for a system: its default isn't the system's
	for i, n := range names {
		if f, ok := sysOf[strings.ToLower(n)]; ok {
			gamesOf[i] = f
			continue
		}
		var at []string // where its games are, as the share names them (not those in another of them)
		for _, rp := range strings.Split(own[i]["roms"]["rom_path"], "|") {
			if wp := winPath(rl, rp); wp != "" {
				if p, ok := t.find(wp); ok && !slices.Contains(at, p) {
					at = append(at, p)
				}
			}
		}
		all := slices.Clone(at)
		at = slices.DeleteFunc(at, func(p string) bool {
			return slices.ContainsFunc(all, func(q string) bool { return q != p && within(p, q) })
		})
		of := map[string]bool{} // the systems those are in ("": none)
		for _, p := range at {
			of[homeIn(p)] = true
		}
		switch {
		case len(of) != 1:
		case !of[""]:
			for f := range of {
				aliases[n], gamesOf[i], wheel[i] = f, f, true
			}
		case len(at) == 1 && !slices.ContainsFunc(apart, func(a string) bool { return within(at[0], a) }):
			sy := System{Name: SystemName(n), Folder: at[0], Alias: n}
			if sy.Home = homeOf(sy); !holds(sy.Home) {
				more, gamesOf[i] = append(more, sy), sy.Folder
			}
		}
	}
	if len(pt.Emulators) == 0 {
		return aliases, more, nil, nil
	}

	uses, runs = map[string][]string{}, map[string][]string{}
	for i, secs := range own {
		if gamesOf[i] == "" {
			continue
		}
		emus := map[string]bool{}
		if d := secs["roms"]["default_emulator"]; d != "" {
			emus[strings.ToLower(d)] = true
		}
		for s := range secs {
			if s != "roms" && s != "" {
				emus[s] = true
			}
		}
		for e := range emus {
			p := secs[e]["emu_path"]
			if p == "" {
				p = global[e]["emu_path"]
			}
			f := emulatorFolder(pt, p)
			if f == "" {
				f = emulatorFolder(pt, e)
			}
			addUse(uses, f, gamesOf[i])
			if !wheel[i] && e == strings.ToLower(secs["roms"]["default_emulator"]) {
				addUse(runs, f, gamesOf[i])
			}
		}
	}
	return aliases, more, uses, runs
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
