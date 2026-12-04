package share

import (
	"slices"
	"strings"
	"testing"
)

// lbBuild: a LaunchBox build with what a pick of one system shouldn't bring along: platforms
// it lists with no games here, platforms taken out of it with their art left behind,
// strategy guides among its manuals, its update installers, backups and image cache, and
// TeknoParrot's emulator beside its two big game folders.
func lbBuild(t *testing.T) (*Index, ReadFile) {
	ix := testBuild(t, map[string]int64{
		"LaunchBox/LaunchBox.exe": 0, "LaunchBox/Data/Platforms.xml": 0, "LaunchBox/Data/Emulators.xml": 0,
		"LaunchBox/Data/Playlists/Mario Collection.xml": 0,
		"LaunchBox/Data/Platforms/Nintendo 64.xml":      0, "LaunchBox/Data/Platforms/Nintendo Famicom.xml": 0,
		"LaunchBox/Games/Nintendo 64/Turbo Badger (USA).z64": 0, "LaunchBox/Games/Nintendo Famicom/Echo Lagoon (Japan).nes": 0,
		"LaunchBox/Images/Nintendo 64/Box - Front/Turbo Badger.png": 0, "LaunchBox/Images/Nintendo Famicom/Box - Front/Echo Lagoon.png": 0,
		"LaunchBox/Images/Sega Model 2/Box - Front/Fist Circuit.png":        0, // listed, no games here
		"LaunchBox/Images/Neo Geo MVS/Box - Front/Pixel Harbor.png":         0, // taken out of LaunchBox: art in two places
		"LaunchBox/Images/TurboGrafx-16/Box - Front/Gravity.png":            0, // in one place only: stays with the rest
		"LaunchBox/Images/Platforms/Nintendo 64/Clear Logo/Nintendo 64.png": 0,
		"LaunchBox/Images/Cache-LB/thumb.png":                               0,
		"LaunchBox/Videos/Nintendo 64/Turbo Badger.mp4":                     0, "LaunchBox/Videos/Sega Model 2/Fist Circuit.mp4": 0,
		"LaunchBox/Videos/Neo Geo MVS/Pixel Harbor.mp4": 0, "LaunchBox/Videos/Mario Collection/Mario.mp4": 0,
		"LaunchBox/Videos/Platforms/Nintendo 64.mp4": 0, "LaunchBox/Videos/Platforms/Nintendo Famicom.mp4": 0, "LaunchBox/Videos/Platforms/Sega Model 2.mp4": 0,
		"LaunchBox/Manuals/Nintendo 64/Turbo Badger.pdf": 0, "LaunchBox/Manuals/Sega Model 2/Fist Circuit.pdf": 0,
		"LaunchBox/Manuals/Strategy Guides/Turbo Badger Guide.pdf": 2e9,
		"LaunchBox/Updates/LaunchBox-13.1-Setup.exe":               0, "LaunchBox/Backups/Nintendo 64_2019-05-24.xml": 0, "LaunchBox/Logs/debug.log": 0,
		"LaunchBox/Emulators/Mupen64Plus/mupen64plus.exe": 0, "LaunchBox/Emulators/Model2/emulator.exe": 0, "LaunchBox/Emulators/Model2/roms/fistc.zip": 0,
		"TeknoParrot/Games/Speed Gremlin/game.exe": big, "TeknoParrot/GamesNotAdded/Fist Circuit/game.exe": big * 3 / 4,
		"TeknoParrot/Emulator/tp.exe": 0, "TeknoParrot/APM3-ID.txt": 0,
	})
	return ix, testReader(map[string]string{
		"LaunchBox/Data/Platforms.xml": `<LaunchBox><Platform><Name>Nintendo 64</Name></Platform><Platform><Name>Nintendo Famicom</Name></Platform>
<Platform><Name>Sega Model 2</Name></Platform><PlatformCategory><Name>Arcade</Name></PlatformCategory></LaunchBox>`,
		"LaunchBox/Data/Emulators.xml": `<LaunchBox><Emulator><ID>e1</ID><ApplicationPath>Emulators\Mupen64Plus\mupen64plus.exe</ApplicationPath></Emulator>
<Emulator><ID>e2</ID><ApplicationPath>Emulators\Model2\emulator.exe</ApplicationPath></Emulator>
<EmulatorPlatform><Emulator>e1</Emulator><Platform>Nintendo 64</Platform><Default>true</Default></EmulatorPlatform>
<EmulatorPlatform><Emulator>e2</Emulator><Platform>Sega Model 2</Platform><Default>true</Default></EmulatorPlatform></LaunchBox>`,
	})
}

func TestPartsLaunchBoxLeftBehind(t *testing.T) {
	ix, read := lbBuild(t)
	pt, err := ix.SystemParts(read)
	if err != nil || pt == nil {
		t.Fatal(err, pt == nil)
	}
	ng := pt.NoGames
	if !slices.Equal(sorted(ng.Names), []string{"Neo Geo MVS", "Sega Model 2"}) {
		t.Errorf("no games here: %v", ng.Names)
	}
	wantNG := []string{"LaunchBox/Images/Neo Geo MVS", "LaunchBox/Images/Sega Model 2", "LaunchBox/Manuals/Sega Model 2",
		"LaunchBox/Videos/Neo Geo MVS", "LaunchBox/Videos/Platforms/Sega Model 2.mp4", "LaunchBox/Videos/Sega Model 2"}
	if got := sorted(append(append([]string{}, ng.Folders...), ng.Paths...)); !slices.Equal(got, wantNG) {
		t.Errorf("no games here:\n%v\nwant\n%v", got, wantNG)
	}
	if o := ng.Of["sega model 2"]; o == nil || len(o.Folders) != 3 || len(o.Paths) != 1 {
		t.Errorf("Sega Model 2's own: %+v", o)
	}
	var extras []string
	for _, x := range pt.Extras {
		extras = append(extras, x.Folder)
	}
	if want := []string{"LaunchBox/Manuals/Strategy Guides", "TeknoParrot/Games", "TeknoParrot/GamesNotAdded"}; !slices.Equal(sorted(extras), want) {
		t.Errorf("extras %v, want %v", extras, want)
	}
	if len(pt.ExtraWith) != 1 || pt.ExtraWith[0].Folder != "TeknoParrot" || !slices.Equal(pt.ExtraWith[0].Dirs, []string{"TeknoParrot/Emulator"}) ||
		!slices.Equal(pt.ExtraWith[0].Paths, []string{"TeknoParrot/APM3-ID.txt"}) || pt.ExtraWith[0].Files != 2 {
		t.Errorf("with TeknoParrot's games: %+v", pt.ExtraWith)
	}
	if want := []string{"LaunchBox/Backups", "LaunchBox/Images/Cache-LB", "LaunchBox/Logs", "LaunchBox/Updates"}; !slices.Equal(sorted(pt.LeftOut.Folders), want) || pt.LeftOut.Files != 4 {
		t.Errorf("left out %v (%d files), want %v", pt.LeftOut.Folders, pt.LeftOut.Files, want)
	}
	for _, e := range pt.Emulators {
		if e.Folder == "LaunchBox/Emulators/Model2" && !slices.Equal(e.Also, []string{"Sega Model 2"}) {
			t.Errorf("Model 2's platforms: %v", e.Also)
		}
	}
	// what's left over (TurboGrafx-16's art in one place, the playlist's videos) is neither
	for _, p := range append(append(append([]string{}, ng.Folders...), extras...), pt.LeftOut.Folders...) {
		if strings.Contains(p, "TurboGrafx") || strings.Contains(p, "Mario") {
			t.Errorf("%s should stay with the rest", p)
		}
	}
}

func sorted(l []string) []string {
	l = append([]string{}, l...)
	slices.Sort(l)
	return l
}
