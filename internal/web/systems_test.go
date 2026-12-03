package web

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"usnfetch/internal/app"
	"usnfetch/internal/share"
)

// A LaunchBox build cut up by system: each platform's games, artwork, videos, manuals and
// game list go with it; the emulators go one by one, and a big collection beside it on its
// own; LaunchBox itself goes with any pick. (Other front-ends: share/parts_test.go.)
func TestPickSystems(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f0-1.usnindex")
	b, err := share.NewBuilder(p)
	if err != nil {
		t.Fatal(err)
	}
	files := []string{
		"LaunchBox/LaunchBox.exe", "LaunchBox/Core/LaunchBox.dll", "LaunchBox/Themes/Default/Theme.xaml",
		"LaunchBox/Data/Platforms.xml", "LaunchBox/Data/Emulators.xml", "LaunchBox/Data/Playlists/Favourites.xml",
		"LaunchBox/Data/Platforms/Nintendo 64.xml", "LaunchBox/Data/Platforms/Sega Genesis.xml", "LaunchBox/Data/Platforms/Sony Playstation.xml",
		"LaunchBox/Games/Nintendo 64/Turbo Badger (USA).z64", "LaunchBox/Games/Nintendo 64/Gravity Orchard (USA).z64",
		"LaunchBox/Games/Sega Genesis/Echo Lagoon (USA).md", "LaunchBox/Games/Sony Playstation/Pixel Harbor (USA).chd",
		"LaunchBox/Images/Nintendo 64/Box - Front/Turbo Badger.png", "LaunchBox/Images/Sega Genesis/Box - Front/Echo Lagoon.png",
		"LaunchBox/Images/Sony Playstation/Box - Front/Pixel Harbor.png", "LaunchBox/Images/Platforms/Nintendo 64/Clear Logo/Nintendo 64.png",
		"LaunchBox/Images/Platforms/Sony Playstation/Clear Logo/Sony Playstation.png",
		"LaunchBox/Videos/Nintendo 64/Turbo Badger.mp4", "LaunchBox/Videos/Sega Genesis/Echo Lagoon.mp4",
		"LaunchBox/Manuals/Sony Playstation/Pixel Harbor.pdf",
		"LaunchBox/Emulators/RetroArch/retroarch.exe", "LaunchBox/Emulators/DuckStation/duckstation.exe", "LaunchBox/Emulators/MAME/mame.exe",
		"Collection/Games/Speed Gremlin/game.exe", // a big collection beside LaunchBox: a tick of its own
	}
	sizeOf := func(i int) int64 {
		if strings.HasPrefix(files[i], "Collection/") {
			return 30e9
		}
		return int64(10 * (i + 1))
	}
	d := &share.Doc{SegSize: 100}
	for i, f := range files {
		d.Files = append(d.Files, share.FileRec{FileID: string(rune('a' + i)), Path: f, Size: sizeOf(i), Segments: []int64{int64(i)}})
	}
	if err := b.ApplyDoc(d, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(nil); err != nil {
		t.Fatal(err)
	}
	ix, err := share.OpenIndex(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	if err := ix.EnsureTree(nil); err != nil {
		t.Fatal(err)
	}
	pt, err := ix.SystemParts(nil)
	if err != nil || pt == nil {
		t.Fatalf("no parts: %v", err)
	}
	if pt.EmuDir != "LaunchBox/Emulators" || len(pt.Emulators) != 3 || pt.Base != "LaunchBox" || pt.Frontend != share.LaunchBox {
		t.Fatalf("emulators: %q %v, base %q, front-end %q", pt.EmuDir, pt.Emulators, pt.Base, pt.Frontend)
	}
	if len(pt.Extras) != 1 || pt.Extras[0].Folder != "Collection" {
		t.Fatalf("extras: %+v", pt.Extras)
	}
	var total int64
	for _, sp := range pt.Systems {
		total += sp.Size
	}
	for _, e := range pt.Emulators {
		total += e.Size
	}
	total += pt.Extras[0].Size
	if total >= pt.Size {
		t.Errorf("the systems and emulators are all of it (%d of %d): LaunchBox itself is missing", total, pt.Size)
	}

	// Nintendo 64 and Sega Genesis, with RetroArch, without the collection
	sel, err := pickSystems(ix, nil, []string{"LaunchBox/Games/Nintendo 64", "LaunchBox/Games/Sega Genesis"}, []string{"LaunchBox/Emulators/RetroArch"}, []string{}, false)
	if err != nil {
		t.Fatal(err)
	}
	j := &app.Job{FileSel: sel.sel}
	var got, left []string
	var size int64
	for i, f := range files {
		if j.Wants(f) {
			got = append(got, f)
			size += sizeOf(i)
		} else {
			left = append(left, f)
		}
	}
	sort.Strings(left)
	want := []string{"Collection/Games/Speed Gremlin/game.exe", "LaunchBox/Data/Platforms/Sony Playstation.xml", "LaunchBox/Emulators/DuckStation/duckstation.exe", "LaunchBox/Emulators/MAME/mame.exe",
		"LaunchBox/Games/Sony Playstation/Pixel Harbor (USA).chd", "LaunchBox/Images/Platforms/Sony Playstation/Clear Logo/Sony Playstation.png",
		"LaunchBox/Images/Sony Playstation/Box - Front/Pixel Harbor.png", "LaunchBox/Manuals/Sony Playstation/Pixel Harbor.pdf"}
	if strings.Join(left, "\n") != strings.Join(want, "\n") {
		t.Errorf("left out:\n  %s\nwant:\n  %s", strings.Join(left, "\n  "), strings.Join(want, "\n  "))
	}
	if sel.count != int64(len(got)) || sel.size != size {
		t.Errorf("counted %d files, %d bytes; they're %d, %d", sel.count, sel.size, len(got), size)
	}
	if l := pickedLabel(sel); l != "Mega Drive / Genesis, Nintendo 64" {
		t.Errorf("label %q", l)
	}
	// one copy per game still sees the picked systems' games folders
	if sysIn, _ := systemsIn(ix, sel); len(sysIn) != 2 {
		t.Errorf("systems taken whole: %v", sysIn)
	}

	// the collection and the emulators come only when they're named
	for _, c := range []struct {
		extras []string
		want   bool
	}{{nil, false}, {[]string{"Collection"}, true}} {
		with, err := pickSystems(ix, nil, []string{"LaunchBox/Games/Nintendo 64"}, nil, c.extras, false)
		if err != nil {
			t.Fatal(err)
		}
		j := &app.Job{FileSel: with.sel}
		if j.Wants("Collection/Games/Speed Gremlin/game.exe") != c.want || j.Wants("LaunchBox/Emulators/RetroArch/retroarch.exe") {
			t.Errorf("extras %v: collection %v (want %v), RetroArch %v", c.extras, j.Wants("Collection/Games/Speed Gremlin/game.exe"), c.want, j.Wants("LaunchBox/Emulators/RetroArch/retroarch.exe"))
		}
	}

	// everything picked: the whole share (RetroBat's BIOS: TestPickSystemsBios)
	all, err := pickSystems(ix, nil, []string{"LaunchBox/Games/Nintendo 64", "LaunchBox/Games/Sega Genesis", "LaunchBox/Games/Sony Playstation"},
		[]string{"LaunchBox/Emulators/RetroArch", "LaunchBox/Emulators/DuckStation", "LaunchBox/Emulators/MAME"}, []string{"Collection"}, true)
	if err != nil || all.sel != nil || all.count != int64(len(files)) {
		t.Errorf("all of it: %v, %d files, %v", all.sel, all.count, err)
	}
	// with one copy per game the games are narrowed; LaunchBox, its game lists, the art, the
	// emulators and the collection all still come
	one, _, _, err := testServer(t).onePerGame(ix, all)
	if err != nil {
		t.Fatal(err)
	}
	j = &app.Job{FileSel: one.sel}
	for _, f := range []string{"LaunchBox/LaunchBox.exe", "LaunchBox/Data/Platforms/Nintendo 64.xml", "LaunchBox/Images/Sega Genesis/Box - Front/Echo Lagoon.png",
		"LaunchBox/Emulators/RetroArch/retroarch.exe", "Collection/Games/Speed Gremlin/game.exe", "LaunchBox/Games/Nintendo 64/Turbo Badger (USA).z64"} {
		if !j.Wants(f) {
			t.Errorf("one copy per game of the whole build left out %s", f)
		}
	}
	if one.count != int64(len(files)) { // a copy of each game already
		t.Errorf("one copy per game of the whole build: %d files, want %d", one.count, len(files))
	}
}

// A RetroBat build's BIOS files come with the systems that use them: the PS1 BIOS with
// PlayStation, the Neo Geo BIOS and MAME's folder with MAME and Neo Geo, PCSX2's with PS2;
// what it can't tell of (a note, the MSX machines) with any pick. A big folder ticked in a
// BIOS folder (PCSX2's texture packs) comes with that folder's BIOS.
func TestPickSystemsBios(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f0-2.usnindex")
	b, err := share.NewBuilder(p)
	if err != nil {
		t.Fatal(err)
	}
	files := []string{
		"RetroBat/retrobat.exe", "RetroBat/roms/psx/Pixel Harbor (USA).chd", "RetroBat/roms/mame/rallyx.zip",
		"RetroBat/roms/neogeo/kof98.zip", "RetroBat/roms/ps2/Cloud Pilot (USA).iso",
		"RetroBat/bios/scph5501.bin", "RetroBat/bios/neogeo.zip", "RetroBat/bios/readme.txt", "RetroBat/bios/Machines/MSX/config.ini",
		"RetroBat/bios/mame/samples/rallyx.zip", "RetroBat/bios/pcsx2/bios/scph39001.bin", "RetroBat/bios/pcsx2/textures/SLUS-00001/a.dds",
	}
	sizeOf := func(f string) int64 {
		if strings.Contains(f, "/textures/") {
			return 30e9
		}
		return 1000
	}
	d := &share.Doc{SegSize: 100}
	for i, f := range files {
		d.Files = append(d.Files, share.FileRec{FileID: string(rune('a' + i)), Path: f, Size: sizeOf(f), Segments: []int64{int64(i)}})
	}
	if err := b.ApplyDoc(d, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(nil); err != nil {
		t.Fatal(err)
	}
	ix, err := share.OpenIndex(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	if err := ix.EnsureTree(nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		systems, extras []string
		want            string // the BIOS folder's files that come
	}{
		{[]string{"RetroBat/roms/psx"}, nil, "Machines/MSX/config.ini readme.txt scph5501.bin"},
		{[]string{"RetroBat/roms/mame"}, nil, "Machines/MSX/config.ini mame/samples/rallyx.zip neogeo.zip readme.txt"},
		{[]string{"RetroBat/roms/ps2"}, nil, "Machines/MSX/config.ini pcsx2/bios/scph39001.bin readme.txt"},
		{[]string{"RetroBat/roms/psx"}, []string{"RetroBat/bios/pcsx2/textures"},
			"Machines/MSX/config.ini pcsx2/bios/scph39001.bin pcsx2/textures/SLUS-00001/a.dds readme.txt scph5501.bin"},
	} {
		sel, err := pickSystems(ix, nil, c.systems, nil, c.extras, false)
		if err != nil {
			t.Fatal(err)
		}
		j := &app.Job{FileSel: sel.sel}
		var got []string
		for _, f := range files {
			if b, ok := strings.CutPrefix(f, "RetroBat/bios/"); ok && j.Wants(f) {
				got = append(got, b)
			}
		}
		sort.Strings(got)
		if strings.Join(got, " ") != c.want {
			t.Errorf("%v %v: BIOS folder files\n  %s\nwant\n  %s", c.systems, c.extras, strings.Join(got, " "), c.want)
		}
	}
	// what goes first: the system's games, then what goes with it (its BIOS), then the rest
	sel, err := pickSystems(ix, nil, []string{"RetroBat/roms/psx"}, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(sel.order); got != "[[RetroBat/roms/psx/] [RetroBat/bios/scph5501.bin]]" {
		t.Errorf("order %s", got)
	}
}

// What's named for systems with no games here (a roms folder of scraped art, its saves)
// comes only when it's ticked, and the systems list says how much it is.
func TestPickSystemsNoGames(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f0-3.usnindex")
	b, err := share.NewBuilder(p)
	if err != nil {
		t.Fatal(err)
	}
	files := []string{
		"userdata/system/batocera.conf", "userdata/roms/n64/Turbo Badger (USA).z64", "userdata/roms/n64/Gravity Orchard (USA).z64",
		"userdata/roms/psx/Pixel Harbor (USA).chd", "userdata/roms/psx/Echo Lagoon (USA).chd", "userdata/saves/psx/Pixel Harbor.srm",
		"userdata/roms/3ds/_info.txt", "userdata/roms/3ds/images/Sky Lantern.png", "userdata/saves/3ds/Sky Lantern.sav",
	}
	d := &share.Doc{SegSize: 100}
	for i, f := range files {
		d.Files = append(d.Files, share.FileRec{FileID: string(rune('a' + i)), Path: f, Size: 1000, Segments: []int64{int64(i)}})
	}
	if err := b.ApplyDoc(d, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(nil); err != nil {
		t.Fatal(err)
	}
	ix, err := share.OpenIndex(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	if err := ix.EnsureTree(nil); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{false, true} {
		sel, err := pickSystems(ix, nil, []string{"userdata/roms/psx"}, nil, nil, on)
		if err != nil {
			t.Fatal(err)
		}
		j := &app.Job{FileSel: sel.sel}
		if j.Wants("userdata/roms/3ds/images/Sky Lantern.png") != on || j.Wants("userdata/saves/3ds/Sky Lantern.sav") != on {
			t.Errorf("no games ticked %v: 3ds's art %v, saves %v", on, j.Wants("userdata/roms/3ds/images/Sky Lantern.png"), j.Wants("userdata/saves/3ds/Sky Lantern.sav"))
		}
		if !j.Wants("userdata/roms/psx/Pixel Harbor (USA).chd") || !j.Wants("userdata/system/batocera.conf") || j.Wants("userdata/roms/n64/Turbo Badger (USA).z64") {
			t.Errorf("no games ticked %v: the pick itself changed", on)
		}
		if want := int64(3 + 1); !on && sel.count != want { // psx's 3 and Batocera's own; not n64's or 3ds's
			t.Errorf("no games ticked %v: %d files, want %d", on, sel.count, want)
		}
	}
}
