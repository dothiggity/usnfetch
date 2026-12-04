package share

import (
	"slices"
	"strings"
	"testing"
)

// noneUnder: no part but the BIOS ones claims anything under folder p.
func noneUnder(t *testing.T, pt *Parts, p string) {
	t.Helper()
	var claimed []string
	for _, sp := range pt.Systems {
		claimed = append(append(claimed, sp.Folders...), sp.Paths...)
	}
	claimed = append(append(claimed, pt.NoGames.Folders...), pt.NoGames.Paths...)
	for _, w := range pt.ExtraWith {
		claimed = append(append(claimed, w.Dirs...), w.Paths...)
	}
	claimed = append(claimed, pt.LeftOut.Folders...)
	for _, c := range claimed {
		if within(c, p) {
			t.Errorf("%s is in a part other than the BIOS ones", c)
		}
	}
}

func biosFor(pt *Parts, p string) []string {
	for _, b := range pt.Bios {
		if b.Path == p {
			return b.Systems
		}
	}
	return nil
}

// A BIOS folder is never cut up by system, not even when its files are named like systems
// with games here and systems with none (Batocera's NAOMI with only its _info.txt): each
// BIOS file goes with the systems that use it.
func TestPartsBiosNotCutBySystem(t *testing.T) {
	ix := testBuild(t, map[string]int64{
		"userdata/system/batocera.conf":  0,
		"userdata/roms/neogeo/kof98.zip": 0, "userdata/roms/fbneo/sf2.zip": 0, "userdata/roms/naomi/_info.txt": 0,
		"userdata/bios/neogeo.zip": 7, "userdata/bios/naomi.zip": 5, "userdata/bios/scph5501.bin": 3,
	})
	pt, err := ix.SystemParts(nil)
	if err != nil || pt == nil {
		t.Fatal(err, pt == nil)
	}
	noneUnder(t, pt, "userdata/bios")
	if sys := biosFor(pt, "userdata/bios/neogeo.zip"); !slices.Contains(sys, "userdata/roms/fbneo") || !slices.Contains(sys, "userdata/roms/neogeo") {
		t.Errorf("neogeo.zip goes with %v, want Neo Geo and FinalBurn Neo", sys)
	}
}

// What's left of a folder offered as its big folders keeps out a BIOS folder deep in it
// (a collection's RetroArch system folder): its BIOS goes with the systems that use it.
func TestPartsExtraWithKeepsBios(t *testing.T) {
	ix := testBuild(t, map[string]int64{
		"RetroBat/retrobat.exe": 0, "RetroBat/roms/psx/Pixel Harbor (USA).chd": 0, "RetroBat/roms/n64/Turbo Badger (USA).z64": 0,
		"Collection/roms/a.bin": big, "Collection/videos/a.mp4": big,
		"Collection/retroarch/retroarch.exe": 0, "Collection/retroarch/system/scph5501.bin": 5, "Collection/readme.txt": 0,
	})
	pt, err := ix.SystemParts(nil)
	if err != nil || pt == nil {
		t.Fatal(err, pt == nil)
	}
	if len(pt.ExtraWith) != 1 || slices.Contains(pt.ExtraWith[0].Dirs, "Collection/retroarch") || !slices.Equal(pt.ExtraWith[0].Paths, []string{"Collection/readme.txt"}) {
		t.Errorf("with the collection: %+v", pt.ExtraWith)
	}
	if sys := biosFor(pt, "Collection/retroarch/system/scph5501.bin"); !slices.Equal(sys, []string{"RetroBat/roms/psx"}) {
		t.Errorf("the collection's PS1 BIOS goes with %v", sys)
	}
}

// LaunchBox: a platform whose games folder is named otherwise, and that Platforms.xml doesn't
// point at, keeps its art (it isn't a platform with no games here); its cache folders laid
// out per platform are left out whole, not counted in the platforms'.
func TestPartsLaunchBoxConsoleNameAndCache(t *testing.T) {
	ix := testBuild(t, map[string]int64{
		"LaunchBox/LaunchBox.exe": 0, "LaunchBox/Data/Platforms.xml": 0,
		"LaunchBox/Games/NES/Echo Lagoon (USA).nes": 0, "LaunchBox/Games/Nintendo 64/Turbo Badger (USA).z64": 0,
		"LaunchBox/Images/Nintendo Entertainment System/Box - Front/Echo Lagoon.png": 0,
		"LaunchBox/Videos/Nintendo Entertainment System/Echo Lagoon.mp4":             0,
		"LaunchBox/Images/Nintendo 64/Box - Front/Turbo Badger.png":                  0,
		"LaunchBox/Games/Genesis/Pixel Harbor (USA).md":                              0, "LaunchBox/Images/Sega Genesis/Box - Front/Pixel Harbor.png": 0,
		"LaunchBox/Videos/Sega Genesis/Pixel Harbor.mp4":  0,
		"LaunchBox/Images/Cache-LB/Nintendo 64/thumb.png": 0, "LaunchBox/Images/Cache-LB/Nintendo Entertainment System/thumb.png": 0,
		"LaunchBox/Backups/Nintendo 64.xml": 0, "LaunchBox/Backups/Nintendo Entertainment System.xml": 0,
	})
	// NES: a whole path to its games folder; Sega Genesis: none, another name of the console
	pt, err := ix.SystemParts(testReader(map[string]string{
		"LaunchBox/Data/Platforms.xml": `<LaunchBox><Platform><Name>Nintendo Entertainment System</Name><Folder>D:\Old\Games\NES</Folder></Platform>
<Platform><Name>Nintendo 64</Name></Platform><Platform><Name>Sega Genesis</Name><Folder></Folder></Platform></LaunchBox>`,
	}))
	if err != nil || pt == nil {
		t.Fatal(err, pt == nil)
	}
	if len(pt.NoGames.Names) > 0 {
		t.Errorf("no games here: %v", pt.NoGames.Names)
	}
	art := map[string][]string{"LaunchBox/Games/NES": {"LaunchBox/Images/Nintendo Entertainment System", "LaunchBox/Videos/Nintendo Entertainment System"},
		"LaunchBox/Games/Genesis": {"LaunchBox/Images/Sega Genesis", "LaunchBox/Videos/Sega Genesis"}}
	for _, sp := range pt.Systems {
		for _, f := range art[sp.Folder] {
			if !slices.Contains(sp.Folders, f) {
				t.Errorf("%s: %s isn't its (%v)", sp.Folder, f, sp.Folders)
			}
		}
	}
	noneUnder(t, pt, "LaunchBox/Images/Cache-LB/Nintendo 64") // not in any system's part
	for _, sp := range pt.Systems {
		for _, f := range append(append([]string{}, sp.Folders...), sp.Paths...) {
			if strings.Contains(f, "Cache-LB") || strings.Contains(f, "Backups") {
				t.Errorf("%s: %s is left out of every pick", sp.Folder, f)
			}
		}
	}
	if want := []string{"LaunchBox/Backups", "LaunchBox/Images/Cache-LB"}; !slices.Equal(sorted(pt.LeftOut.Folders), want) || pt.LeftOut.Files != 4 {
		t.Errorf("left out %v (%d files)", pt.LeftOut.Folders, pt.LeftOut.Files)
	}
}

// Without LaunchBox's platform list (it couldn't be read), art named for no platform here is
// left with the rest: a platform taken out can't be told from one named otherwise.
func TestPartsLaunchBoxNoPlatformList(t *testing.T) {
	ix, _ := lbBuild(t)
	pt, err := ix.SystemParts(nil)
	if err != nil || pt == nil {
		t.Fatal(err, pt == nil)
	}
	if len(pt.NoGames.Names) > 0 {
		t.Errorf("no games here without the platform list: %v", pt.NoGames.Names)
	}
}
