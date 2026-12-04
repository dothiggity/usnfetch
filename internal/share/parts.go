package share

import (
	"database/sql"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"
)

// Picking systems: what of a build goes with each of its systems, so a download can take a
// few of them. A system's own folder is its (its games; HyperSpin's Arcade/<system>, games in
// its Roms folder); so is every folder named like it in a folder laid out one per system
// (LaunchBox's Images/<platform>, Videos/<platform> and Manuals/<platform>; HyperSpin's
// Databases/<system>, Media/<system> and RocketLauncher's settings and media;
// EmulationStation's saves, downloaded_media/<system> and game lists), and every file named
// like it among files laid out one per system (LaunchBox's Data/Platforms/<platform>.xml,
// which lists the platform's games). The emulators folder beside the games goes emulator by
// emulator. Big folders that go with no system (another collection of games, say) get a
// tick of their own. BIOS files go with the systems that use them, when that can be told
// (biosparts.go). The rest (the front-end itself, its themes, playlists, BIOS files of no
// system it can tell) goes with any pick.
//
// "Laid out one per system": every one of a folder's subfolders (or files) is named like one
// of the build's systems (Manuals often has only a few), or at least two are and they're at
// least 30% of them. A folder that happens to hold one among others (an emulator called MAME
// beside a MAME games folder) isn't.
//
// The front-end's own settings say more where the build has them (frontends.go): the names
// LaunchBox gives platforms whose games folder is named otherwise ("Arcade (MAME)", games in
// Games/Arcade), and which systems use which emulator (LaunchBox, RetroBat, HyperSpin).

// SystemPart is a system of a build and everything of the build that goes with it.
type SystemPart struct {
	System
	Size    int64    `json:"size"`
	Files   int64    `json:"files"`
	Folders []string `json:"-"` // its folders, taken whole
	Paths   []string `json:"-"` // its own files elsewhere, as the share names them
}

// EmulatorPart is one emulator's folder.
type EmulatorPart struct {
	Name    string   `json:"name"`
	Folder  string   `json:"folder"`
	Size    int64    `json:"size"`
	Files   int64    `json:"files"`
	Systems []string `json:"systems"` // the folders of the systems that use it (when Parts.UsesKnown)
	Runs    []string `json:"runs"`    // those it's the default emulator of
	Also    []string `json:"also"`    // what else the front-end has use it, by its name (a platform with its games in the emulator's folder)
}

// ExtraPart is a big folder that goes with no system: a tick of its own.
type ExtraPart struct {
	Folder string `json:"folder"`
	Size   int64  `json:"size"`
	Files  int64  `json:"files"`
	// With: the folder it was offered from, beside other big ones (TeknoParrot, for its Games
	// and GamesNotAdded); what else is in that one (its emulator) comes with any of them
	// (Parts.ExtraWith). "" when it's offered whole.
	With string `json:"with,omitempty"`
}

// ExtraWith: what's left of a folder offered as the big folders in it: it comes with any of
// them, not with every pick.
type ExtraWith struct {
	Folder string   // the folder (ExtraPart.With)
	Dirs   []string // its other folders, taken whole
	Paths  []string // its own files
	Size   int64
	Files  int64
}

// LeftOut: what a front-end makes or keeps for itself that a pick has no use for (LaunchBox's
// update installers, backups of its lists, its image cache): never part of a pick.
type LeftOut struct {
	Folders []string
	Size    int64
	Files   int64
}

// BiosPart is a BIOS file, or an emulator's folder in a BIOS folder, that comes with any of
// the systems that use it.
type BiosPart struct {
	Path    string   `json:"path"` // as the share names it
	Folder  bool     `json:"folder"`
	Size    int64    `json:"size"` // a folder's, less the big folders in it (ExtraPart)
	Files   int64    `json:"files"`
	Systems []string `json:"systems"` // the folders of the systems that use it
}

// NoGamesPart: what's named for the systems the front-end has that have no games in the build
// (HyperSpin's menus of games kept elsewhere, their videos and themes; roms folders of nothing
// but art): a tick of its own, not part of every pick.
type NoGamesPart struct {
	Names   []string // the systems, by the front-end's names, most first
	Folders []string // taken whole
	Paths   []string // files elsewhere (HyperSpin's main menu video of one)
	Size    int64
	Files   int64
	// Of: each one's folders and files, by its name in lower case: a LaunchBox platform whose
	// games are in an emulator's folder has them come with that emulator (EmulatorPart.Also)
	Of map[string]*NoGamesOf
}

// NoGamesOf: what's named for one system with no games here.
type NoGamesOf struct {
	Folders []string
	Paths   []string
	Size    int64
	Files   int64
}

// add counts folder or file p, of that size, as named for system l (lower case).
func (ng *NoGamesPart) add(l, p string, folder bool, size, files int64) {
	if folder {
		ng.Folders = append(ng.Folders, p)
	} else {
		ng.Paths = append(ng.Paths, p)
	}
	ng.Size += size
	ng.Files += files
	if ng.Of == nil {
		ng.Of = map[string]*NoGamesOf{}
	}
	o := ng.Of[l]
	if o == nil {
		o = &NoGamesOf{}
		ng.Of[l] = o
	}
	if folder {
		o.Folders = append(o.Folders, p)
	} else {
		o.Paths = append(o.Paths, p)
	}
	o.Size += size
	o.Files += files
}

// Parts is a build cut up by system.
type Parts struct {
	Systems   []SystemPart
	Emulators []EmulatorPart
	Extras    []ExtraPart // biggest first
	ExtraWith []ExtraWith // what comes with any of the extras offered from one folder
	LeftOut   LeftOut     // never part of a pick
	NoGames   NoGamesPart
	Bios      []BiosPart // what comes with the systems that use it (biosParts)
	EmuDir    string     // the emulators folder ("" when there is none)
	Base      string     // the front-end's folder ("LaunchBox", "RetroBat"; "" = the share's top)
	Frontend  string     // LaunchBox, RetroBat, HyperSpin, Batocera; "" when not known
	UsesKnown bool       // the build says which systems use each emulator
	Size      int64      // the whole share
	Files     int64
}

// ReadFile reads one of the build's files whole, if it's at most max bytes; nil and no error
// when the build has no such file (or it can't be read without downloading the share's index).
type ReadFile func(p string, max int64) ([]byte, error)

// notEmulator: folders in an emulators folder that hold what the emulators share, not one of
// them (RetroBat's saves and shader cache): they come along with the front-end.
var notEmulator = map[string]bool{"saves": true, "savestates": true, "states": true, "shadercache": true, "shader cache": true,
	"cache": true, "logs": true, "screenshots": true}

// laidOut: that many of a folder's subfolders (or files) named like systems, of that many,
// make it a folder laid out one per system.
func laidOut(matches, of int64) bool {
	return matches >= 1 && matches == of || matches >= 2 && matches*10 >= of*3
}

// laidOutIn: laidOut for folder p of a build whose front-end is in base, stricter away from
// it: there one or two folders named like systems are just names (a game's "script/arcade").
// One alone counts near the front-end's own folders (its Manuals with one platform's).
func laidOutIn(p, base string, matches, of int64) bool {
	if !laidOut(matches, of) {
		return false
	}
	if !within(p, base) {
		return matches >= 3
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(p, base), "/")
	return matches >= 2 || rel == "" || strings.Count(rel, "/") < 2
}

// within: p is folder a, or in it ("" holds everything).
func within(p, a string) bool { return a == "" || p == a || strings.HasPrefix(p, a+"/") }

func parentOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}

// homeOf: a system's own folder: its games folder, or the folder that's in for HyperSpin
// ("Arcade/Sony Playstation 2", the games in its Roms; "Arcade/Sega CD", in its CDImages).
func homeOf(sy System) string {
	if sy.Home != "" {
		return sy.Home
	}
	if b := strings.ToLower(path.Base(sy.Folder)); (b == "roms" || b == "games") && strings.Contains(sy.Folder, "/") {
		return parentOf(sy.Folder)
	}
	return sy.Folder
}

// OwnName: what the build calls the system: its folder's name ("Nintendo Entertainment
// System"), or HyperSpin's for it ("Commodore Amiga CD32"); not its games folder's ("Roms").
func (sy System) OwnName() string {
	if sy.Alias != "" {
		return sy.Alias
	}
	return path.Base(homeOf(sy))
}

// SystemParts cuts the build up by system (see above); nil when it has fewer than two
// systems (nothing to pick from). read gets the front-end's settings files. Worked out once
// per index, unless reading one failed: the dialog and the download that follows it use the
// same cut. Read only.
func (ix *Index) SystemParts(read ReadFile) (*Parts, error) {
	ix.partsMu.Lock()
	defer ix.partsMu.Unlock()
	if ix.partsDone {
		return ix.parts, nil
	}
	pt, whole, err := ix.systemParts(read)
	if err == nil && whole {
		ix.parts, ix.partsDone = pt, true
	}
	return pt, err
}

// tdir: a folder of the tree, as systemParts goes through it.
type tdir struct {
	did                 int64
	name, path          string
	size, count, nfiles int64
}

// tree: the build's folders, as systemParts reads them.
type tree struct {
	dirs []tdir
	kids map[int64][]int
	at   map[string]int // path -> its folder
}

// find: the folder at p, its names in any case ("Settings/MAME" for "Settings/Mame").
func (t tree) find(p string) (string, bool) {
	if _, ok := t.at[p]; ok {
		return p, true
	}
	i, ok := t.at[""]
	if !ok || p == "" {
		return "", false
	}
	for _, seg := range strings.Split(p, "/") {
		next := -1
		for _, k := range t.kids[t.dirs[i].did] {
			if strings.EqualFold(t.dirs[k].name, seg) {
				next = k
				break
			}
		}
		if next < 0 {
			return "", false
		}
		i = next
	}
	return t.dirs[i].path, true
}

// children: the folders in folder p.
func (t tree) children(p string) []tdir {
	i, ok := t.at[p]
	if !ok {
		return nil
	}
	var out []tdir
	for _, k := range t.kids[t.dirs[i].did] {
		out = append(out, t.dirs[k])
	}
	return out
}

// whole: false when a front-end's settings file couldn't be read (worth another go).
func (ix *Index) systemParts(read ReadFile) (pt *Parts, whole bool, err error) {
	systems, err := ix.Inside()
	if err != nil || len(systems) < 2 {
		return nil, true, err
	}
	rows, err := ix.db.Query("SELECT did, parent, name, path, size, count, nfiles FROM dirs")
	if err != nil {
		return nil, false, err
	}
	var dirs []tdir
	kids := map[int64][]int{}
	at := map[string]int{} // path -> its folder
	root := -1
	for rows.Next() {
		var d tdir
		var parent, size, count, nfiles sql.NullInt64
		var name, p sql.NullString
		if err := rows.Scan(&d.did, &parent, &name, &p, &size, &count, &nfiles); err != nil {
			rows.Close()
			return nil, false, err
		}
		d.name, d.path, d.size, d.count, d.nfiles = name.String, p.String, size.Int64, count.Int64, nfiles.Int64
		if d.did == 0 {
			root = len(dirs)
		} else {
			kids[parent.Int64] = append(kids[parent.Int64], len(dirs))
		}
		at[d.path] = len(dirs)
		dirs = append(dirs, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if root < 0 {
		return nil, true, nil
	}

	pt = &Parts{Size: dirs[root].size, Files: dirs[root].count}
	for _, sy := range systems {
		pt.Systems = append(pt.Systems, SystemPart{System: sy})
	}
	homes := map[string]int{} // a system's own folder -> its part
	roots := map[string]int{} // folders holding systems' own folders -> how many
	place := func() {
		clear(homes)
		clear(roots)
		for i, sp := range pt.Systems {
			homes[homeOf(sp.System)] = i
			roots[parentOf(homeOf(sp.System))]++
		}
	}
	place()
	gamesAt, most := "", -1 // the folder holding the most of them
	for r, n := range roots {
		if n > most || n == most && r < gamesAt {
			gamesAt, most = r, n
		}
	}
	inHome := func(p string) bool {
		for q := p; ; q = parentOf(q) {
			if _, ok := homes[q]; ok {
				return true
			}
			if q == "" {
				return false
			}
		}
	}
	pt.Frontend, pt.Base = ix.frontend(dirs, kids, at, gamesAt)
	pt.LeftOut = leftOut(pt, tree{dirs, kids, at})

	// the emulators folder: beside the games or above them, not in a system's (the largest, if more)
	emu := -1
	for i, d := range dirs {
		if d.did != 0 && strings.EqualFold(d.name, "emulators") && within(gamesAt, parentOf(d.path)) && !within(gamesAt, d.path) && !inHome(d.path) &&
			(emu < 0 || d.size > dirs[emu].size) {
			emu = i
		}
	}
	if emu >= 0 {
		pt.EmuDir = dirs[emu].path
		for _, k := range kids[dirs[emu].did] {
			d := dirs[k]
			if Hidden(d.name) || notEmulator[strings.ToLower(d.name)] { // with the rest: no one ticks those
				continue
			}
			pt.Emulators = append(pt.Emulators, EmulatorPart{Name: d.name, Folder: d.path, Size: d.size, Files: d.count})
		}
		sort.Slice(pt.Emulators, func(i, j int) bool {
			return strings.ToLower(pt.Emulators[i].Name) < strings.ToLower(pt.Emulators[j].Name)
		})
	}

	// what the front-end's settings say: other names of systems, systems kept elsewhere, and
	// which use each emulator
	fe := frontendInfo(pt, tree{dirs, kids, at}, read)
	whole = fe.whole
	if len(fe.more) > 0 {
		for _, sy := range fe.more {
			i, ok := at[sy.Folder]
			if !ok {
				continue
			}
			g, err := ix.gamesAt(sy.Name, sy.Folder, dirs[i].did)
			if err != nil {
				return nil, false, err
			}
			if len(g) > 0 {
				sy.Games = int64(len(g))
				pt.Systems = append(pt.Systems, SystemPart{System: sy})
			}
		}
		sort.SliceStable(pt.Systems, func(i, j int) bool {
			a, b := pt.Systems[i], pt.Systems[j]
			if a.Games != b.Games {
				return a.Games > b.Games
			}
			return a.Name < b.Name
		})
		place()
	}
	byKey := map[string]int{} // a system's folder name (or another name for it), lower case -> its part
	isSystem := map[string]bool{}
	for i, sp := range pt.Systems {
		byKey[strings.ToLower(path.Base(homeOf(sp.System)))] = i
		isSystem[sp.Folder] = true
	}
	for i, sp := range pt.Systems {
		if a := strings.ToLower(sp.Alias); a != "" {
			if _, taken := byKey[a]; !taken {
				byKey[a] = i
			}
		}
	}
	for name, folder := range fe.aliases {
		for i, sp := range pt.Systems {
			if _, taken := byKey[strings.ToLower(name)]; !taken && sp.Folder == folder {
				byKey[strings.ToLower(name)] = i
			}
		}
	}
	// LaunchBox: a platform whose games folder is named otherwise, and that Platforms.xml
	// doesn't point at (no Folder, or a whole path), is that system all the same when its name
	// is another for the same console ("Nintendo Entertainment System", games in Games/NES)
	byConsole := func(n string) bool {
		l := strings.ToLower(n)
		if _, ok := byKey[l]; ok {
			return true
		}
		for i, sp := range pt.Systems {
			if strings.EqualFold(SystemName(n), sp.Name) {
				byKey[l] = i
				return true
			}
		}
		return false
	}
	if pt.Frontend == LaunchBox {
		for _, n := range fe.names {
			byConsole(n)
		}
	}
	if fe.uses != nil {
		pt.UsesKnown = true
		for i := range pt.Emulators {
			e := &pt.Emulators[i]
			for _, f := range fe.uses[e.Folder] {
				if isSystem[f] {
					e.Systems = append(e.Systems, f)
				}
			}
			for _, f := range fe.runs[e.Folder] {
				if isSystem[f] {
					e.Runs = append(e.Runs, f)
				}
			}
			e.Systems, e.Runs, e.Also = append([]string{}, e.Systems...), append([]string{}, e.Runs...), append([]string{}, fe.also[e.Folder]...)
			sort.Strings(e.Systems)
			sort.Strings(e.Runs)
			sort.Strings(e.Also)
		}
	}

	// a folder holding the systems' folders or the emulators folder is never one system's
	holds := func(p string) bool {
		for r := range roots {
			if within(r, p) {
				return true
			}
		}
		return pt.EmuDir != "" && within(pt.EmuDir, p)
	}
	// the systems the front-end has with no games here: the ones it lists (HyperSpin's
	// databases, RetroBat's es_systems.cfg), and folders beside the systems' named for one with
	// nothing but art and lists in them (Batocera's roms folders); what's named for them is
	// NoGames, not the rest
	idle := map[string]string{} // their names, lower case -> as the front-end names them
	idleDir := map[int]bool{}   // folders beside the systems' that are theirs
	idleSize := map[string]int64{}
	for _, n := range fe.names {
		if l := strings.ToLower(n); l != "main menu" && idle[l] == "" {
			if _, ok := byKey[l]; !ok {
				idle[l] = n
			}
		}
	}
	if pt.Frontend == LaunchBox && len(fe.names) > 0 { // (without its platform list, gone can't be told from named otherwise)
		gone, err := ix.launchBoxGone(pt, tree{dirs, kids, at}, byKey, idle)
		if err != nil {
			return nil, false, err
		}
		for l, n := range gone {
			if !byConsole(n) {
				idle[l] = n
			}
		}
	}
	for r := range roots {
		i, ok := at[r]
		if !ok {
			continue
		}
		for _, k := range kids[dirs[i].did] {
			d := dirs[k]
			l := strings.ToLower(d.name)
			if _, ok := homes[d.path]; ok || holds(d.path) || d.path == pt.EmuDir {
				continue
			}
			if _, ok := byKey[l]; ok {
				continue
			}
			if (idle[l] != "" || SystemName(d.name) != d.name) && ix.onlyArt(dirs, kids, k) {
				idleDir[k] = true
				if idle[l] == "" {
					idle[l] = d.name
				}
			}
		}
	}
	take := func(sys int, d tdir) {
		p := &pt.Systems[sys]
		p.Folders = append(p.Folders, d.path)
		p.Size += d.size
		p.Files += d.count
	}
	takeIdle := func(d tdir) {
		pt.NoGames.add(strings.ToLower(d.name), d.path, true, d.size, d.count)
		idleSize[strings.ToLower(d.name)] += d.size
	}
	// a BIOS folder is never cut up by system: its files and folders go with the systems that
	// use them (biosParts), one often with several (neogeo.zip with every arcade system)
	inBios := func(p string) bool {
		for q := p; q != ""; q = parentOf(q) {
			if biosFolder(q) {
				return true
			}
		}
		return false
	}
	left := map[string]bool{} // never part of a pick, and nothing in them goes with a system
	for _, f := range pt.LeftOut.Folders {
		left[f] = true
	}
	var lists []int   // folders whose own files might be laid out one per system
	var visited []int // folders that go with no system (some of what's in them might)
	var visit func(i int)
	visit = func(i int) {
		d := dirs[i]
		if left[d.path] {
			return
		}
		visited = append(visited, i)
		if d.nfiles >= 2 && d.nfiles <= 5000 && !inBios(d.path) {
			lists = append(lists, i)
		}
		ks := kids[d.did]
		if d.path == pt.EmuDir && pt.EmuDir != "" {
			return // emulator by emulator
		}
		if _, ok := roots[d.path]; ok {
			for _, k := range ks {
				if sys, ok := homes[dirs[k].path]; ok {
					take(sys, dirs[k])
				} else if idleDir[k] {
					takeIdle(dirs[k])
				} else {
					visit(k) // its BIOS or artwork folder, the front-end's own: the rest
				}
			}
			return
		}
		var m, own int64 // named like systems, and of them like ones with games here
		for _, k := range ks {
			l := strings.ToLower(dirs[k].name)
			if _, ok := byKey[l]; (ok || idle[l] != "") && !holds(dirs[k].path) {
				m++
				if ok {
					own++
				}
			}
		}
		perSystem := own > 0 && !inBios(d.path) && laidOutIn(d.path, pt.Base, m, int64(len(ks)))
		for _, k := range ks {
			l := strings.ToLower(dirs[k].name)
			sys, ok := byKey[l]
			switch {
			case !perSystem || holds(dirs[k].path):
				visit(k)
			case ok:
				take(sys, dirs[k])
			case idle[l] != "":
				takeIdle(dirs[k])
			default:
				visit(k)
			}
		}
	}
	visit(root)
	shown := maps.Clone(idle) // and the main menu's of menus no longer in the build
	if err := ix.systemFiles(pt, dirs, lists, byKey, idle, shown, idleSize); err != nil {
		return nil, false, err
	}
	ng := &pt.NoGames
	for n := range idleSize {
		ng.Names = append(ng.Names, n)
	}
	sort.Slice(ng.Names, func(i, j int) bool {
		a, b := ng.Names[i], ng.Names[j]
		return idleSize[a] > idleSize[b] || idleSize[a] == idleSize[b] && a < b
	})
	for i, n := range ng.Names { // as the front-end names it
		ng.Names[i] = shown[n]
	}
	if pt.Extras, pt.ExtraWith, err = ix.extras(pt, dirs, kids, visited); err != nil {
		return nil, false, err
	}
	if pt.Bios, err = ix.biosParts(pt, dirs, kids, visited); err != nil {
		return nil, false, err
	}
	return pt, whole, nil
}

// systemFiles: files named like systems, among files laid out that way (and those named for
// systems with no games here: NoGames, idle as in systemParts; HyperSpin's main menu has a
// video and a theme for each). A big build has a million files in these folders: their names
// come from the folder index alone, in the file's order (anything more reads every file's
// row, seconds), and only the systems' files are looked up.
func (ix *Index) systemFiles(pt *Parts, dirs []tdir, lists []int, byKey map[string]int, idle, shown map[string]string, idleSize map[string]int64) error {
	menu := path.Join(pt.Base, "Media", "Main Menu")
	mainMenu := func(p string) bool { return pt.Frontend == HyperSpin && p != menu && within(p, menu) }
	found := map[int64]map[string]int{} // a folder laid out per system -> its systems' files -> the system
	sort.Slice(lists, func(i, j int) bool { return dirs[lists[i]].did < dirs[lists[j]].did })
	for start := 0; start < len(lists); start += 500 {
		part := lists[start:min(start+500, len(lists))]
		args := make([]any, len(part))
		in := map[int64]tdir{}
		for k, i := range part {
			args[k] = dirs[i].did
			in[dirs[i].did] = dirs[i]
		}
		rows, err := ix.db.Query("SELECT did, name FROM dir_files WHERE did IN ("+marks(len(part))+")", args...)
		if err != nil {
			return err
		}
		hits := map[int64]map[string]int{}
		own := map[int64]bool{}        // a file named for a system with games here
		others := map[int64][]string{} // in HyperSpin's main menu: files named for no system with games
		for rows.Next() {
			var did int64
			var name sql.NullString
			if err := rows.Scan(&did, &name); err != nil {
				rows.Close()
				return err
			}
			ext := path.Ext(name.String)
			stem := strings.ToLower(strings.TrimSuffix(name.String, ext))
			sys, ok := byKey[stem]
			own[did] = own[did] || ok && ext != ""
			if !ok && idle[stem] != "" {
				sys, ok = -1, true
			}
			if ok && ext != "" {
				if hits[did] == nil {
					hits[did] = map[string]int{}
				}
				hits[did][name.String] = sys
			} else if ext != "" && mainMenu(in[did].path) && !hyperSpinOwn[stem] { // (its default theme is its own)
				others[did] = append(others[did], name.String)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for did, hs := range hits {
			if d := in[did]; own[did] && laidOutIn(d.path, pt.Base, int64(len(hs)), d.nfiles) {
				// the main menu's videos, themes and wheels are one per menu: the rest are of
				// menus with no games here (taken out of the build since)
				for _, n := range others[did] {
					stem := strings.TrimSuffix(n, path.Ext(n))
					if l := strings.ToLower(stem); shown[l] == "" {
						shown[l] = stem
					}
					hs[n] = -1
				}
				found[did] = hs
			}
		}
	}
	for did, hs := range found {
		names := make([]any, 0, len(hs))
		for n := range hs {
			names = append(names, n)
		}
		for start := 0; start < len(names); start += 500 {
			part := names[start:min(start+500, len(names))]
			rows, err := ix.db.Query("SELECT df.name, f.path, f.size FROM dir_files df JOIN files f ON f.fid = df.fid WHERE df.did = ? AND df.name IN ("+marks(len(part))+")",
				append([]any{did}, part...)...)
			if err != nil {
				return err
			}
			for rows.Next() {
				var name, p sql.NullString
				var size sql.NullInt64
				if err := rows.Scan(&name, &p, &size); err != nil {
					rows.Close()
					return err
				}
				if sys := hs[name.String]; sys >= 0 {
					sp := &pt.Systems[sys]
					sp.Paths = append(sp.Paths, p.String)
					sp.Size += size.Int64
					sp.Files++
				} else {
					l := strings.ToLower(strings.TrimSuffix(name.String, path.Ext(name.String)))
					pt.NoGames.add(l, p.String, false, size.Int64, 1)
					idleSize[l] += size.Int64
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
	}
	for i := range pt.Systems {
		sort.Strings(pt.Systems[i].Paths)
	}
	sort.Strings(pt.NoGames.Paths)
	return nil
}

// artExt: what a system's folder with no games in it holds: art, videos, sounds, manuals,
// game lists and notes.
var artExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".bmp": true, ".webp": true, ".svg": true,
	".tga": true, ".ico": true, ".mp4": true, ".mkv": true, ".avi": true, ".flv": true, ".webm": true, ".m4v": true, ".mov": true,
	".wmv": true, ".mpg": true, ".mpeg": true, ".mp3": true, ".ogg": true, ".wav": true, ".flac": true, ".pdf": true, ".cbz": true,
	".txt": true, ".nfo": true, ".xml": true, ".ini": true, ".cfg": true, ".json": true, ".html": true, ".htm": true, ".md": true,
	".url": true, ".lnk": true, ".db": true, ".swf": true}

// onlyArt: folder i holds nothing but artExt files (or nothing); not one of more than 20,000
// files (that many is games the build's layout hides).
func (ix *Index) onlyArt(dirs []tdir, kids map[int64][]int, i int) bool {
	if dirs[i].count > 20000 {
		return false
	}
	var dids []any
	queue := []int{i}
	for len(queue) > 0 {
		j := queue[0]
		queue = queue[1:]
		if dirs[j].nfiles > 0 {
			dids = append(dids, dirs[j].did)
		}
		queue = append(queue, kids[dirs[j].did]...)
	}
	for start := 0; start < len(dids); start += 500 {
		part := dids[start:min(start+500, len(dids))]
		rows, err := ix.db.Query("SELECT name FROM dir_files WHERE did IN ("+marks(len(part))+")", part...)
		if err != nil {
			return false
		}
		for rows.Next() {
			var name sql.NullString
			if rows.Scan(&name) != nil || !artExt[strings.ToLower(path.Ext(name.String))] {
				rows.Close()
				return false
			}
		}
		rows.Close()
	}
	return true
}

// marks: n SQL placeholders, "?,?,?".
func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// launchBoxOwn: folders among LaunchBox's platforms' art and videos that are its own.
var launchBoxOwn = map[string]bool{"platforms": true, "platform icons": true, "platform categories": true, "playlists": true,
	"badges": true, "media packs": true, "cache-lb": true, "cache-bb": true}

// launchBoxGone: platforms taken out of LaunchBox with their art left behind: folders in its
// Images, Videos, Manuals, Music and Images/Platforms named for no platform it has (byKey,
// idle), no playlist of its (Data/Playlists) and none of its own, in two of those at least
// (one alone may be something else: strategy guides in Manuals). Lower case -> as named.
func (ix *Index) launchBoxGone(pt *Parts, t tree, byKey map[string]int, idle map[string]string) (map[string]string, error) {
	playlist := map[string]bool{}
	if p, ok := t.find(path.Join(pt.Base, "Data", "Playlists")); ok {
		rows, err := ix.db.Query("SELECT name FROM dir_files WHERE did = ?", t.dirs[t.at[p]].did)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var n sql.NullString
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return nil, err
			}
			playlist[strings.ToLower(strings.TrimSuffix(n.String, path.Ext(n.String)))] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	seen, named := map[string]int{}, map[string]string{}
	for _, place := range []string{"Images", "Videos", "Manuals", "Music", "Images/Platforms"} {
		p, ok := t.find(path.Join(pt.Base, place))
		if !ok {
			continue
		}
		for _, d := range t.children(p) {
			l := strings.ToLower(d.name)
			if _, sys := byKey[l]; sys || idle[l] != "" || launchBoxOwn[l] || playlist[l] || Hidden(d.name) {
				continue
			}
			seen[l]++
			if named[l] == "" {
				named[l] = d.name
			}
		}
	}
	out := map[string]string{}
	for l, n := range seen {
		if n >= 2 {
			out[l] = named[l]
		}
	}
	return out, nil
}

// launchBoxLeftOut: what LaunchBox keeps for itself in its folder: installers of its past
// updates, backups of its lists, its logs, and its image cache (made again as it's used).
var launchBoxLeftOut = []string{"Updates", "Backups", "Logs", "Images/Cache-LB", "Images/Cache-BB"}

// leftOut: what of the front-end's own a pick never takes (LeftOut). Worked out before the
// build is cut up by system, which then leaves these alone; not one holding a system's games.
func leftOut(pt *Parts, t tree) LeftOut {
	var lo LeftOut
	if pt.Frontend != LaunchBox {
		return lo
	}
	for _, rel := range launchBoxLeftOut {
		p, ok := t.find(path.Join(pt.Base, rel))
		if !ok || slices.ContainsFunc(pt.Systems, func(sp SystemPart) bool { return within(homeOf(sp.System), p) }) {
			continue
		}
		d := t.dirs[t.at[p]]
		lo.Folders = append(lo.Folders, p)
		lo.Size += d.size
		lo.Files += d.count
	}
	return lo
}

// mediaLeast: the least a folder among LaunchBox's platforms' art, videos, manuals or music
// that's no platform's is to be a tick of its own (strategy guides, playlists' videos), not
// part of every pick.
const mediaLeast = 1e9

// extras: the big folders that go with no system and hold nothing that does (TeknoParrot's
// games beside a LaunchBox; a front-end's second collection), biggest first, at most 8: at
// least 10 GB and 0.5% of the build. One holding two or more that big is offered as those,
// and the rest of it comes with any of them (ExtraWith: TeknoParrot's emulator). In
// LaunchBox's Images, Videos, Manuals and Music, a folder of no platform's is one from 1 GB.
// A BIOS folder never is: its BIOS files go with any pick. Only what's big in it and holds no
// BIOS is (bigBios: PCSX2's texture packs, Mupen64Plus's hi-res textures).
func (ix *Index) extras(pt *Parts, dirs []tdir, kids map[int64][]int, visited []int) ([]ExtraPart, []ExtraWith, error) {
	held := map[string]bool{} // folders holding something that goes with a system or is an emulator
	hold := func(p string) {
		for !held[p] {
			held[p] = true
			if p == "" {
				return
			}
			p = parentOf(p)
		}
	}
	for _, sp := range pt.Systems {
		for _, f := range sp.Folders {
			hold(f)
		}
		for _, p := range sp.Paths {
			hold(parentOf(strings.Trim(strings.ReplaceAll(p, "\\", "/"), "/")))
		}
	}
	if pt.EmuDir != "" {
		hold(pt.EmuDir)
	}
	skip := map[string]bool{} // never part of a pick
	for _, f := range pt.LeftOut.Folders {
		skip[f] = true
	}
	media := map[string]bool{}
	if pt.Frontend == LaunchBox {
		for _, m := range []string{"Images", "Videos", "Manuals", "Music"} {
			media[strings.ToLower(path.Join(pt.Base, m))] = true
		}
	}
	hasBios := func(i int) bool { // folder i is a BIOS folder or holds one
		for queue := []int{i}; len(queue) > 0; queue = queue[1:] {
			if biosFolder(dirs[queue[0]].path) {
				return true
			}
			queue = append(queue, kids[dirs[queue[0]].did]...)
		}
		return false
	}
	least := max(10e9, pt.Size/200)
	var out []ExtraPart
	var with []ExtraWith
	var offer func(i int) error
	offer = func(i int) error {
		var big []int
		for _, k := range kids[dirs[i].did] {
			if dirs[k].size >= least {
				big = append(big, k)
			}
		}
		if len(big) < 2 {
			out = append(out, ExtraPart{Folder: dirs[i].path, Size: dirs[i].size, Files: dirs[i].count})
			return nil
		}
		w := ExtraWith{Folder: dirs[i].path, Size: dirs[i].size, Files: dirs[i].count}
		for _, k := range kids[dirs[i].did] {
			switch d := dirs[k]; {
			case d.size >= least:
				w.Size, w.Files = w.Size-d.size, w.Files-d.count
				if err := offer(k); err != nil {
					return err
				}
			case hasBios(k): // its BIOS files go with the systems that use them
				w.Size, w.Files = w.Size-d.size, w.Files-d.count
			default:
				w.Dirs = append(w.Dirs, d.path)
			}
		}
		if dirs[i].nfiles > 0 {
			rows, err := ix.db.Query("SELECT f.path FROM dir_files df JOIN files f ON f.fid = df.fid WHERE df.did = ?", dirs[i].did)
			if err != nil {
				return err
			}
			for rows.Next() {
				var p sql.NullString
				if err := rows.Scan(&p); err != nil {
					rows.Close()
					return err
				}
				w.Paths = append(w.Paths, p.String)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		if w.Files > 0 {
			sort.Strings(w.Paths)
			with = append(with, w)
		}
		return nil
	}
	for _, i := range visited {
		d := dirs[i]
		if d.did == 0 || held[d.path] || !held[parentOf(d.path)] || skip[d.path] {
			continue
		}
		switch {
		case biosFolder(d.path):
			for _, k := range ix.bigBios(dirs, kids, i) {
				out = append(out, ExtraPart{Folder: dirs[k].path, Size: dirs[k].size, Files: dirs[k].count})
			}
		case d.size >= least:
			if err := offer(i); err != nil {
				return nil, nil, err
			}
		case d.size >= mediaLeast && media[strings.ToLower(parentOf(d.path))]:
			out = append(out, ExtraPart{Folder: d.path, Size: d.size, Files: d.count})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	out = out[:min(len(out), 8)]
	// what's left of a folder whose big folders were all cut from the list stays with the rest
	with = slices.DeleteFunc(with, func(w ExtraWith) bool {
		return !slices.ContainsFunc(out, func(x ExtraPart) bool { return within(x.Folder, w.Folder) })
	})
	return out, with, nil
}

// biosFolder: a folder Bioses reads: one named bios, or RetroArch's system folder.
func biosFolder(p string) bool {
	l := strings.ToLower(p)
	return path.Base(l) == "bios" || l == "retroarch/system" || strings.HasSuffix(l, "/retroarch/system")
}

// bigBiosLeast: the least a folder in a BIOS folder is to be a tick of its own (BIOS files
// are MBs; a few hundred for a console's firmware).
const bigBiosLeast = 10e9

// bigBios: the folders in BIOS folder i of at least bigBiosLeast that hold no BIOS. One that
// might (holdsBios, leaving its own folders that big out) is looked into the same way.
func (ix *Index) bigBios(dirs []tdir, kids map[int64][]int, i int) []int {
	var out []int
	for _, k := range kids[dirs[i].did] {
		if dirs[k].size < bigBiosLeast {
			continue
		}
		if ix.holdsBios(dirs, kids, k) {
			out = append(out, ix.bigBios(dirs, kids, k)...)
		} else {
			out = append(out, k)
		}
	}
	return out
}

// holdsBios: folder i, its folders of at least bigBiosLeast left out, might hold BIOS files.
// It has at most biosMaxSub files (more is something else, PCSX2's texture packs, unless a
// BIOS known by its name is in it), and one
// of them is a BIOS known by its name, or one could be a BIOS (not notes, pictures or
// settings, and under 1 GB) and most of the folder isn't files of 1 GB and up (Mupen64Plus's
// texture packs, a few of them small). When it can't tell, yes.
func (ix *Index) holdsBios(dirs []tdir, kids map[int64][]int, i int) bool {
	var big []int
	n := dirs[i].count
	for _, k := range kids[dirs[i].did] {
		if dirs[k].size >= bigBiosLeast {
			big = append(big, k)
			n -= dirs[k].count
		}
	}
	// too many files to go by how they look: only a BIOS known by its name says yes (PCSX2's
	// folder: its BIOS beside texture packs and covers)
	byName := n > biosMaxSub
	var maybe bool
	var all, bulk int64 // bytes, and bytes in files of 1 GB and up
	queue := []int{i}
	for len(queue) > 0 {
		j := queue[0]
		queue = queue[1:]
		rows, err := ix.db.Query("SELECT df.name, f.size FROM dir_files df JOIN files f ON f.fid = df.fid WHERE df.did = ?", dirs[j].did)
		if err != nil {
			return true
		}
		for rows.Next() {
			var name string
			var size sql.NullInt64
			if rows.Scan(&name, &size) != nil {
				continue
			}
			if DescribeBios("", name, size.Int64).Known {
				rows.Close()
				return true
			}
			if byName {
				continue
			}
			all += size.Int64
			if size.Int64 >= 1e9 {
				bulk += size.Int64
			} else if !notBios[strings.ToLower(path.Ext(name))] {
				maybe = true
			}
		}
		rows.Close()
		for _, k := range kids[dirs[j].did] {
			if j != i || !slices.Contains(big, k) {
				queue = append(queue, k)
			}
		}
	}
	return !byName && maybe && bulk*10 < all*9
}
