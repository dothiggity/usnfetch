package web

import (
	"path/filepath"
	"sort"
	"testing"

	"usnfetch/internal/app"
	"usnfetch/internal/share"
)

// A pick of one LaunchBox platform leaves behind what goes with nothing picked: LaunchBox's
// update installers, backups, logs and image cache always; the art of platforms with no
// games here (listed, or taken out with their art left) unless that's ticked, or the
// emulator their games are in is; strategy guides unless ticked; TeknoParrot's emulator
// unless one of its game folders is. (The cut itself: share/partslb_test.go.)
func TestPickSystemsLaunchBoxLeftBehind(t *testing.T) {
	files := map[string]int64{
		"LaunchBox/LaunchBox.exe": 1, "LaunchBox/Data/Platforms.xml": 1, "LaunchBox/Data/Emulators.xml": 1,
		"LaunchBox/Data/Platforms/Nintendo 64.xml": 1, "LaunchBox/Data/Platforms/Nintendo Famicom.xml": 1,
		"LaunchBox/Games/Nintendo 64/Turbo Badger (USA).z64": 1, "LaunchBox/Games/Nintendo Famicom/Echo Lagoon (Japan).nes": 1,
		"LaunchBox/Images/Nintendo 64/Box - Front/Turbo Badger.png": 1, "LaunchBox/Images/Nintendo Famicom/Box - Front/Echo Lagoon.png": 1,
		"LaunchBox/Images/Sega Model 2/Box - Front/Fist Circuit.png": 1, "LaunchBox/Images/Neo Geo MVS/Box - Front/Pixel Harbor.png": 1,
		"LaunchBox/Images/Cache-LB/thumb.png": 1, "LaunchBox/Videos/Nintendo 64/Turbo Badger.mp4": 1,
		"LaunchBox/Videos/Sega Model 2/Fist Circuit.mp4": 1, "LaunchBox/Videos/Neo Geo MVS/Pixel Harbor.mp4": 1,
		"LaunchBox/Videos/Platforms/Nintendo 64.mp4": 1, "LaunchBox/Videos/Platforms/Sega Model 2.mp4": 1, "LaunchBox/Videos/Platforms/Nintendo Famicom.mp4": 1,
		"LaunchBox/Manuals/Nintendo 64/Turbo Badger.pdf": 1, "LaunchBox/Manuals/Sega Model 2/Fist Circuit.pdf": 1,
		"LaunchBox/Manuals/Strategy Guides/Turbo Badger Guide.pdf": 2e9,
		"LaunchBox/Updates/LaunchBox-13.1-Setup.exe":               1, "LaunchBox/Backups/Nintendo 64_2019-05-24.xml": 1, "LaunchBox/Logs/debug.log": 1,
		"LaunchBox/Emulators/Mupen64Plus/mupen64plus.exe": 1, "LaunchBox/Emulators/Model2/emulator.exe": 1,
		"TeknoParrot/Games/Speed Gremlin/game.exe": 30e9, "TeknoParrot/GamesNotAdded/Fist Circuit/game.exe": 20e9,
		"TeknoParrot/Emulator/tp.exe": 1, "TeknoParrot/APM3-ID.txt": 1,
	}
	read := func(p string, max int64) ([]byte, error) {
		return []byte(map[string]string{
			"LaunchBox/Data/Platforms.xml": `<LaunchBox><Platform><Name>Nintendo 64</Name></Platform><Platform><Name>Nintendo Famicom</Name></Platform>
<Platform><Name>Sega Model 2</Name></Platform></LaunchBox>`,
			"LaunchBox/Data/Emulators.xml": `<LaunchBox><Emulator><ID>e1</ID><ApplicationPath>Emulators\Mupen64Plus\mupen64plus.exe</ApplicationPath></Emulator>
<Emulator><ID>e2</ID><ApplicationPath>Emulators\Model2\emulator.exe</ApplicationPath></Emulator>
<EmulatorPlatform><Emulator>e1</Emulator><Platform>Nintendo 64</Platform><Default>true</Default></EmulatorPlatform>
<EmulatorPlatform><Emulator>e2</Emulator><Platform>Sega Model 2</Platform><Default>true</Default></EmulatorPlatform></LaunchBox>`,
		}[p]), nil
	}
	p := filepath.Join(t.TempDir(), "f0-4.usnindex")
	b, err := share.NewBuilder(p)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for f := range files {
		paths = append(paths, f)
	}
	sort.Strings(paths)
	d := &share.Doc{SegSize: 100}
	for i, f := range paths {
		d.Files = append(d.Files, share.FileRec{FileID: string(rune('a' + i)), Path: f, Size: files[f], Segments: []int64{int64(i)}})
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

	never := []string{"LaunchBox/Updates/LaunchBox-13.1-Setup.exe", "LaunchBox/Backups/Nintendo 64_2019-05-24.xml", "LaunchBox/Logs/debug.log", "LaunchBox/Images/Cache-LB/thumb.png"}
	model2 := []string{"LaunchBox/Images/Sega Model 2/Box - Front/Fist Circuit.png", "LaunchBox/Videos/Sega Model 2/Fist Circuit.mp4",
		"LaunchBox/Videos/Platforms/Sega Model 2.mp4", "LaunchBox/Manuals/Sega Model 2/Fist Circuit.pdf"}
	neoGeo := []string{"LaunchBox/Images/Neo Geo MVS/Box - Front/Pixel Harbor.png", "LaunchBox/Videos/Neo Geo MVS/Pixel Harbor.mp4"}
	tp := []string{"TeknoParrot/Emulator/tp.exe", "TeknoParrot/APM3-ID.txt"}
	always := []string{"LaunchBox/LaunchBox.exe", "LaunchBox/Games/Nintendo 64/Turbo Badger (USA).z64", "LaunchBox/Videos/Platforms/Nintendo 64.mp4",
		"LaunchBox/Emulators/Mupen64Plus/mupen64plus.exe"}
	for _, c := range []struct {
		name               string
		emus, extras       []string
		noGames            bool
		want, wantNot      [][]string
		guides, tpGames    bool
		wantModel2Emulator bool
	}{
		{name: "Nintendo 64 alone", emus: []string{"LaunchBox/Emulators/Mupen64Plus"},
			want: [][]string{always}, wantNot: [][]string{never, model2, neoGeo, tp}},
		{name: "with no games here", emus: []string{"LaunchBox/Emulators/Mupen64Plus"}, noGames: true,
			want: [][]string{always, model2, neoGeo}, wantNot: [][]string{never, tp}},
		{name: "with the Model 2 emulator", emus: []string{"LaunchBox/Emulators/Mupen64Plus", "LaunchBox/Emulators/Model2"},
			want: [][]string{always, model2}, wantNot: [][]string{never, neoGeo, tp}, wantModel2Emulator: true},
		{name: "with strategy guides and TeknoParrot's unadded games", emus: []string{"LaunchBox/Emulators/Mupen64Plus"},
			extras: []string{"LaunchBox/Manuals/Strategy Guides", "TeknoParrot/GamesNotAdded"},
			want:   [][]string{always, tp}, wantNot: [][]string{never, model2, neoGeo}, guides: true, tpGames: true},
	} {
		sel, err := pickSystems(ix, read, []string{"LaunchBox/Games/Nintendo 64"}, c.emus, c.extras, c.noGames)
		if err != nil {
			t.Fatal(c.name, err)
		}
		j := &app.Job{FileSel: sel.sel}
		for _, l := range c.want {
			for _, f := range l {
				if !j.Wants(f) {
					t.Errorf("%s: %s left out", c.name, f)
				}
			}
		}
		for _, l := range c.wantNot {
			for _, f := range l {
				if j.Wants(f) {
					t.Errorf("%s: %s came along", c.name, f)
				}
			}
		}
		if j.Wants("LaunchBox/Manuals/Strategy Guides/Turbo Badger Guide.pdf") != c.guides || j.Wants("TeknoParrot/GamesNotAdded/Fist Circuit/game.exe") != c.tpGames ||
			j.Wants("TeknoParrot/Games/Speed Gremlin/game.exe") || j.Wants("LaunchBox/Emulators/Model2/emulator.exe") != c.wantModel2Emulator {
			t.Errorf("%s: guides %v, TeknoParrot's unadded %v, its others %v, Model 2's emulator %v", c.name,
				j.Wants("LaunchBox/Manuals/Strategy Guides/Turbo Badger Guide.pdf"), j.Wants("TeknoParrot/GamesNotAdded/Fist Circuit/game.exe"),
				j.Wants("TeknoParrot/Games/Speed Gremlin/game.exe"), j.Wants("LaunchBox/Emulators/Model2/emulator.exe"))
		}
	}
}
