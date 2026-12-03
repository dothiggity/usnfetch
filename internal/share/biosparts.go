package share

import (
	"database/sql"
	"path"
	"slices"
	"strings"
)

// BIOS files with the systems that use them (Parts.Bios): in a BIOS folder that goes with no
// system, each file known by its name (DescribeBios) and each emulator's or system's folder
// (bios/swanstation, bios/dc, bios/mame) comes with the build's systems that use it, and only
// with them. A BIOS of one system is often another's too: the arcade emulators' folders and
// BIOS sets run Neo Geo, NAOMI and CPS games as well as MAME's; Dreamcast's folder has NAOMI's
// and Atomiswave's BIOS; Dolphin's is GameCube's and Wii's (biosAlso). What can't be told
// (a file known by no name, a folder named for nothing, or for a system the build doesn't
// have) stays with the rest, so every pick has it.

// arcadeSystems: systems the arcade emulators (MAME, FinalBurn) and their BIOS sets serve.
var arcadeSystems = []string{"Arcade", "MAME", "FinalBurn Neo", "FinalBurn Alpha", "Neo Geo", "CPS-1", "CPS-2", "CPS-3",
	"NAOMI", "NAOMI 2", "Atomiswave", "Sega ST-V", "Sega Model 1"}

// biosAlso: other systems a system's BIOS serves (as SystemName names them).
var biosAlso = map[string][]string{
	"Dreamcast":                    {"NAOMI", "NAOMI 2", "Atomiswave"},
	"Nintendo 64":                  {"64DD"},
	"Mega CD / Sega CD":            {"Sega MSU", "Mega Drive MSU-1"},
	"Famicom Disk System":          {"NES"},
	"PC Engine CD / TurboGrafx-CD": {"PC Engine / TurboGrafx-16"},
	"GameCube":                     {"Wii"},
	"Wii":                          {"GameCube"},
	"Saturn":                       {"Sega ST-V"},
	"Game Boy":                     {"Game Boy Color"},
	"Game Boy Color":               {"Game Boy"},
	"SNES":                         {"Satellaview", "Sufami Turbo", "SNES MSU-1"},
}

// biosFileAlso: BIOS files known by name that serve systems besides the one they're filed
// under (lower case).
var biosFileAlso = map[string][]string{"64dd_ipl.bin": {"64DD"}, "bs-x.bin": {"Satellaview"}, "stbios.bin": {"Sufami Turbo"},
	"sgb_bios.bin": {"Game Boy", "Game Boy Color"}, "sgb.boot.rom": {"Game Boy", "Game Boy Color"}, "sgb2.boot.rom": {"Game Boy", "Game Boy Color"}}

// biosUsers: whether a system (by its name for people) uses a BIOS of this system (file: the
// BIOS file's name, "" for a folder). Amiga's and MSX's are their whole families'.
func biosUsers(system, file string) func(name string) bool {
	if system == "" {
		return func(string) bool { return false }
	}
	set := map[string]bool{}
	add := func(ns ...string) {
		for _, n := range ns {
			set[strings.ToLower(n)] = true
		}
	}
	add(system)
	add(biosAlso[system]...)
	add(biosFileAlso[strings.ToLower(file)]...)
	if slices.Contains(arcadeSystems, system) {
		add(arcadeSystems...)
	}
	family := "" // the start of every name in the family
	switch l := strings.ToLower(system); {
	case strings.HasPrefix(l, "amiga"):
		family = "amiga"
	case strings.HasPrefix(l, "msx"):
		family = "msx"
	}
	return func(name string) bool {
		n := strings.ToLower(name)
		if i := strings.Index(n, " ("); i > 0 && strings.HasSuffix(n, ")") && !set[n] { // "PlayStation (translations)": PlayStation's
			n = n[:i]
		}
		return set[n] || family != "" && (strings.HasPrefix(n, family) || family == "amiga" && strings.Contains(n, "cdtv"))
	}
}

// biosParts: the BIOS files and folders of the build's BIOS folders that go with no system
// (the outermost ones), each with the systems that use it; none without users in the build.
func (ix *Index) biosParts(pt *Parts, dirs []tdir, kids map[int64][]int, visited []int) ([]BiosPart, error) {
	var taken []string // folders that go with a system or are an emulator's
	files := map[string]bool{}
	for _, sp := range pt.Systems {
		taken = append(taken, sp.Folders...)
		for _, p := range sp.Paths {
			files[p] = true
		}
	}
	if pt.EmuDir != "" {
		taken = append(taken, pt.EmuDir)
	}
	var extras []string // what's in a big folder offered as a tick of its own goes with that tick
	for _, x := range pt.Extras {
		extras = append(extras, x.Folder)
	}
	in := func(p string, l []string) bool {
		return slices.ContainsFunc(l, func(a string) bool { return within(p, a) })
	}
	users := func(system, file string) []string {
		uses := biosUsers(system, file)
		var out []string
		for _, sp := range pt.Systems {
			if uses(sp.Name) {
				out = append(out, sp.Folder)
			}
		}
		return out
	}
	var out []BiosPart
	for _, i := range visited {
		d := dirs[i]
		if d.did == 0 || !biosFolder(d.path) || in(d.path, taken) || in(d.path, extras) {
			continue
		}
		inner := false // in another BIOS folder (PCSX2's own, in bios/pcsx2): that one's
		for q := parentOf(d.path); q != ""; q = parentOf(q) {
			inner = inner || biosFolder(q)
		}
		if inner {
			continue
		}
		for _, k := range kids[d.did] {
			sub := dirs[k]
			if in(sub.path, taken) || in(sub.path, extras) || slices.ContainsFunc(taken, func(a string) bool { return within(a, sub.path) }) {
				continue
			}
			sys := users(systemIn("", sub.name), "")
			if len(sys) == 0 {
				continue
			}
			bp := BiosPart{Path: sub.path, Folder: true, Size: sub.size, Files: sub.count, Systems: sys}
			for _, x := range pt.Extras {
				if within(x.Folder, sub.path) {
					bp.Size, bp.Files = bp.Size-x.Size, bp.Files-x.Files
				}
			}
			out = append(out, bp)
		}
		rows, err := ix.db.Query("SELECT df.name, f.path, f.size FROM dir_files df JOIN files f ON f.fid = df.fid WHERE df.did = ? ORDER BY df.name", d.did)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var name, p string
			var size sql.NullInt64
			if err := rows.Scan(&name, &p, &size); err != nil {
				rows.Close()
				return nil, err
			}
			if files[p] || notBios[strings.ToLower(path.Ext(name))] {
				continue
			}
			if b := DescribeBios("", name, size.Int64); b.Known {
				if sys := users(b.System, name); len(sys) > 0 {
					out = append(out, BiosPart{Path: p, Size: size.Int64, Files: 1, Systems: sys})
				}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}
