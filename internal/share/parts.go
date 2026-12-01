package share

import (
	"database/sql"
	"path"
	"sort"
	"strings"
)

// Picking systems: what of a build goes with each of its systems, so a download can take a
// few of them. A system's games folder is its own; so is every folder named like it in a
// folder laid out one per system (LaunchBox's Images/<platform>, Videos/<platform> and
// Manuals/<platform>, EmulationStation's downloaded_media/<system> and game lists), and
// every file named like it among files laid out one per system (LaunchBox's
// Data/Platforms/<platform>.xml, which lists the platform's games). The emulators folder
// beside the games folder goes emulator by emulator. The rest (the front-end itself, its
// themes, BIOS files, playlists) goes with any pick.
//
// "Laid out one per system": every one of a folder's subfolders (or files) is named like one
// of the build's systems (Manuals often has only a few), or at least two are and they're at
// least 30% of them. A folder that happens to hold one among others (an emulator called MAME
// beside a MAME games folder) isn't.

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
	Name   string `json:"name"`
	Folder string `json:"folder"`
	Size   int64  `json:"size"`
	Files  int64  `json:"files"`
}

// Parts is a build cut up by system.
type Parts struct {
	Systems   []SystemPart
	Emulators []EmulatorPart
	EmuDir    string // the emulators folder ("" when there is none)
	Base      string // the folder holding the games folder ("LaunchBox", "RetroBat"; "" = the share's top)
	Size      int64  // the whole share
	Files     int64
}

// laidOut: that many of a folder's subfolders (or files) named like systems, of that many,
// make it a folder laid out one per system.
func laidOut(matches, of int64) bool {
	return matches >= 1 && matches == of || matches >= 2 && matches*10 >= of*3
}

// within: p is folder a, or in it ("" holds everything).
func within(p, a string) bool { return a == "" || p == a || strings.HasPrefix(p, a+"/") }

func parentOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}

// SystemParts cuts the build up by system (see above); nil when it has fewer than two
// systems (nothing to pick from). Worked out once per index: the dialog and the download
// that follows it use the same cut. Read only.
func (ix *Index) SystemParts() (*Parts, error) {
	ix.partsMu.Lock()
	defer ix.partsMu.Unlock()
	if ix.partsDone {
		return ix.parts, nil
	}
	pt, err := ix.systemParts()
	if err == nil {
		ix.parts, ix.partsDone = pt, true
	}
	return pt, err
}

func (ix *Index) systemParts() (*Parts, error) {
	systems, err := ix.Inside()
	if err != nil || len(systems) < 2 {
		return nil, err
	}
	type dir struct {
		did                 int64
		name, path          string
		size, count, nfiles int64
	}
	rows, err := ix.db.Query("SELECT did, parent, name, path, size, count, nfiles FROM dirs")
	if err != nil {
		return nil, err
	}
	var dirs []dir
	kids := map[int64][]int{}
	root := -1
	for rows.Next() {
		var d dir
		var parent, size, count, nfiles sql.NullInt64
		var name, p sql.NullString
		if err := rows.Scan(&d.did, &parent, &name, &p, &size, &count, &nfiles); err != nil {
			rows.Close()
			return nil, err
		}
		d.name, d.path, d.size, d.count, d.nfiles = name.String, p.String, size.Int64, count.Int64, nfiles.Int64
		if d.did == 0 {
			root = len(dirs)
		} else {
			kids[parent.Int64] = append(kids[parent.Int64], len(dirs))
		}
		dirs = append(dirs, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if root < 0 {
		return nil, nil
	}

	// the games folder ("roms", "Games": never the share's top) and the folder it's in
	gamesRoot := parentOf(systems[0].Folder)
	pt := &Parts{Size: dirs[root].size, Files: dirs[root].count, Base: parentOf(gamesRoot)}
	byKey := map[string]int{} // a system folder's name, lower case -> its part
	byPath := map[string]int{}
	for i, sy := range systems {
		pt.Systems = append(pt.Systems, SystemPart{System: sy})
		byKey[strings.ToLower(path.Base(sy.Folder))] = i
		byPath[sy.Folder] = i
	}
	// the emulators folder: beside the games folder or above it, not in it (the largest, if more)
	emu := -1
	for i, d := range dirs {
		if d.did != 0 && strings.EqualFold(d.name, "emulators") && within(pt.Base, parentOf(d.path)) && !within(gamesRoot, d.path) &&
			(emu < 0 || d.size > dirs[emu].size) {
			emu = i
		}
	}
	if emu >= 0 {
		pt.EmuDir = dirs[emu].path
		for _, k := range kids[dirs[emu].did] {
			d := dirs[k]
			pt.Emulators = append(pt.Emulators, EmulatorPart{Name: d.name, Folder: d.path, Size: d.size, Files: d.count})
		}
		sort.Slice(pt.Emulators, func(i, j int) bool {
			return strings.ToLower(pt.Emulators[i].Name) < strings.ToLower(pt.Emulators[j].Name)
		})
	}

	take := func(sys int, d dir) {
		p := &pt.Systems[sys]
		p.Folders = append(p.Folders, d.path)
		p.Size += d.size
		p.Files += d.count
	}
	// a folder holding the games or emulators folder is never one system's
	holds := func(p string) bool { return within(gamesRoot, p) || (pt.EmuDir != "" && within(pt.EmuDir, p)) }
	var lists []int // folders whose own files might be laid out one per system
	var visit func(i int)
	visit = func(i int) {
		d := dirs[i]
		if d.nfiles >= 2 && d.nfiles <= 5000 {
			lists = append(lists, i)
		}
		ks := kids[d.did]
		if d.path == pt.EmuDir && pt.EmuDir != "" {
			return // emulator by emulator
		}
		if d.path == gamesRoot {
			for _, k := range ks {
				if sys, ok := byPath[dirs[k].path]; ok {
					take(sys, dirs[k])
				} else {
					visit(k) // its BIOS or artwork folder: the rest
				}
			}
			return
		}
		var m int64
		for _, k := range ks {
			if _, ok := byKey[strings.ToLower(dirs[k].name)]; ok && !holds(dirs[k].path) {
				m++
			}
		}
		perSystem := laidOut(m, int64(len(ks)))
		for _, k := range ks {
			if sys, ok := byKey[strings.ToLower(dirs[k].name)]; ok && perSystem && !holds(dirs[k].path) {
				take(sys, dirs[k])
			} else {
				visit(k)
			}
		}
	}
	visit(root)

	// files named like systems, among files laid out that way
	for start := 0; start < len(lists); start += 500 {
		part := lists[start:min(start+500, len(lists))]
		args := make([]any, len(part))
		nfiles := map[int64]int64{}
		for k, i := range part {
			args[k] = dirs[i].did
			nfiles[dirs[i].did] = dirs[i].nfiles
		}
		ph := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		rows, err := ix.db.Query("SELECT df.did, df.name, f.path, f.size FROM dir_files df JOIN files f ON f.fid = df.fid WHERE df.did IN ("+ph+")", args...)
		if err != nil {
			return nil, err
		}
		type hit struct {
			sys  int
			path string
			size int64
		}
		hits := map[int64][]hit{}
		for rows.Next() {
			var did int64
			var name, p sql.NullString
			var size sql.NullInt64
			if err := rows.Scan(&did, &name, &p, &size); err != nil {
				rows.Close()
				return nil, err
			}
			ext := path.Ext(name.String)
			if sys, ok := byKey[strings.ToLower(strings.TrimSuffix(name.String, ext))]; ok && ext != "" {
				hits[did] = append(hits[did], hit{sys, p.String, size.Int64})
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		for did, hs := range hits {
			if !laidOut(int64(len(hs)), nfiles[did]) {
				continue
			}
			for _, h := range hs {
				p := &pt.Systems[h.sys]
				p.Paths = append(p.Paths, h.path)
				p.Size += h.size
				p.Files++
			}
		}
	}
	return pt, nil
}
