package web

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"usnfetch/internal/app"
	"usnfetch/internal/share"
)

// A LaunchBox build cut up by system: each platform's games, artwork, videos, manuals and
// game list go with it; the emulators go one by one; LaunchBox itself goes with any pick.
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
	}
	d := &share.Doc{SegSize: 100}
	for i, f := range files {
		d.Files = append(d.Files, share.FileRec{FileID: string(rune('a' + i)), Path: f, Size: int64(10 * (i + 1)), Segments: []int64{int64(i)}})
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
	pt, err := ix.SystemParts()
	if err != nil || pt == nil {
		t.Fatalf("no parts: %v", err)
	}
	if pt.EmuDir != "LaunchBox/Emulators" || len(pt.Emulators) != 3 || pt.Base != "LaunchBox" {
		t.Fatalf("emulators: %q %v, base %q", pt.EmuDir, pt.Emulators, pt.Base)
	}
	var total int64
	for _, sp := range pt.Systems {
		total += sp.Size
	}
	for _, e := range pt.Emulators {
		total += e.Size
	}
	if total >= pt.Size {
		t.Errorf("the systems and emulators are all of it (%d of %d): LaunchBox itself is missing", total, pt.Size)
	}

	// Nintendo 64 and Sega Genesis, with RetroArch
	sel, err := pickSystems(ix, []string{"LaunchBox/Games/Nintendo 64", "LaunchBox/Games/Sega Genesis"}, []string{"LaunchBox/Emulators/RetroArch"})
	if err != nil {
		t.Fatal(err)
	}
	j := &app.Job{FileSel: sel.sel}
	var got, left []string
	var size int64
	for i, f := range files {
		if j.Wants(f) {
			got = append(got, f)
			size += int64(10 * (i + 1))
		} else {
			left = append(left, f)
		}
	}
	sort.Strings(left)
	want := []string{"LaunchBox/Data/Platforms/Sony Playstation.xml", "LaunchBox/Emulators/DuckStation/duckstation.exe", "LaunchBox/Emulators/MAME/mame.exe",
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

	// everything picked: the whole share
	all, err := pickSystems(ix, []string{"LaunchBox/Games/Nintendo 64", "LaunchBox/Games/Sega Genesis", "LaunchBox/Games/Sony Playstation"},
		[]string{"LaunchBox/Emulators/RetroArch", "LaunchBox/Emulators/DuckStation", "LaunchBox/Emulators/MAME"})
	if err != nil || all.sel != nil || all.count != int64(len(files)) {
		t.Errorf("all of it: %v, %d files, %v", all.sel, all.count, err)
	}

	// which emulators each platform uses, from LaunchBox's Emulators.xml
	uses, known := emulatorUsesIn(pt, []byte(`<?xml version="1.0"?><LaunchBox>
<Emulator><ID>e1</ID><ApplicationPath>Emulators\RetroArch\retroarch.exe</ApplicationPath><Title>Retroarch</Title></Emulator>
<Emulator><ID>e2</ID><ApplicationPath>..\LaunchBox\Emulators\DuckStation\duckstation.exe</ApplicationPath></Emulator>
<Emulator><ID>e3</ID><ApplicationPath>Emulators\MAME\mame.exe</ApplicationPath></Emulator>
<EmulatorPlatform><Emulator>e1</Emulator><Platform>Nintendo 64</Platform></EmulatorPlatform>
<EmulatorPlatform><Emulator>e1</Emulator><Platform>Sega Genesis</Platform></EmulatorPlatform>
<EmulatorPlatform><Emulator>e1</Emulator><Platform>Arcade</Platform></EmulatorPlatform>
<EmulatorPlatform><Emulator>e2</Emulator><Platform>Sony PlayStation</Platform></EmulatorPlatform>
</LaunchBox>`))
	if !known || strings.Join(uses["LaunchBox/Emulators/RetroArch"], "|") != "LaunchBox/Games/Nintendo 64|LaunchBox/Games/Sega Genesis" ||
		strings.Join(uses["LaunchBox/Emulators/DuckStation"], "|") != "LaunchBox/Games/Sony Playstation" || len(uses["LaunchBox/Emulators/MAME"]) != 0 {
		t.Errorf("emulator uses: %v (known %v)", uses, known)
	}
}
