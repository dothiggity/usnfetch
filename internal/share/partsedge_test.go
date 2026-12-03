package share

import (
	"fmt"
	"strings"
	"testing"
)

// Layouts that went wrong (the bugcheck before 0.16): each check is on partsOf's words.
func TestPartsEdges(t *testing.T) {
	has := func(t *testing.T, pt *Parts, want, wantNot []string) {
		t.Helper()
		if pt == nil {
			t.Fatal("no parts")
		}
		got := partsOf(pt)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("no %q in:\n%s", w, got)
			}
		}
		for _, w := range wantNot {
			if strings.Contains(got, w) {
				t.Errorf("%q in:\n%s", w, got)
			}
		}
	}

	// PCSX2's BIOS folder with thousands of texture files under 10 GB beside the BIOS: it holds
	// a BIOS, so it's PlayStation 2's, not a tick of its own that leaves the BIOS out
	t.Run("bios beside packs", func(t *testing.T) {
		files := map[string]int64{
			"RetroBat/retrobat.exe": 0, "RetroBat/emulationstation/.emulationstation/es_systems.cfg": 0,
			"RetroBat/roms/ps2/Cloud Pilot (USA).iso": 0, "RetroBat/roms/ps2/Echo Lagoon (USA).iso": 0,
			"RetroBat/roms/n64/Turbo Badger (USA).z64": 0, "RetroBat/roms/n64/Gravity Orchard (USA).z64": 0,
			"RetroBat/emulators/pcsx2/pcsx2.exe":     0,
			"RetroBat/bios/pcsx2/bios/scph39001.bin": 4 << 20, "RetroBat/bios/pcsx2/textures/pack.dds": 9e9, "RetroBat/bios/pcsx2/covers/a.jpg": 2.6e9,
		}
		for i := 0; i < 5200; i++ {
			files[fmt.Sprintf("RetroBat/bios/pcsx2/textures/SLUS-%05d/a.dds", i)] = 0
		}
		pt, err := testBuild(t, files).SystemParts(testReader(nil))
		if err != nil {
			t.Fatal(err)
		}
		has(t, pt, []string{"bios RetroBat/bios/pcsx2 ("}, []string{"extra RetroBat/bios/pcsx2"})
	})

	// a big collection beside the front-end is a tick of its own, BIOS folder and all: its
	// BIOS isn't also one of the front-end's systems'
	t.Run("bios in a collection", func(t *testing.T) {
		pt, err := testBuild(t, map[string]int64{
			"LaunchBox/LaunchBox.exe": 0, "LaunchBox/Data/Platforms.xml": 0, "LaunchBox/Data/Platforms/Sony Playstation.xml": 0,
			"LaunchBox/Games/Sony Playstation/Pixel Harbor (USA).chd": 0, "LaunchBox/Games/Sony Playstation/Tide Pool (USA).chd": 0,
			"LaunchBox/Games/Nintendo 64/Turbo Badger (USA).z64": 0, "LaunchBox/Games/Nintendo 64/Gravity Orchard (USA).z64": 0,
			"LaunchBox/Emulators/DuckStation/duckstation.exe": 0,
			"Collection/roms/psx/Echo Lagoon (USA).chd":       big, "Collection/roms/psx/Moss Engine (USA).chd": 0, "Collection/bios/scph5501.bin": 5,
		}).SystemParts(testReader(nil))
		if err != nil {
			t.Fatal(err)
		}
		has(t, pt, []string{"extra Collection"}, []string{"bios Collection/"})
	})

	// a NAS's folders, saves and a shader cache in the emulators folder aren't emulators (they
	// come along), and a hidden folder in roms isn't a system
	t.Run("not emulators or systems", func(t *testing.T) {
		pt, err := testBuild(t, map[string]int64{
			"RetroBat/retrobat.exe": 0, "RetroBat/emulationstation/.emulationstation/es_systems.cfg": 0,
			"RetroBat/roms/snes/Sky Lantern (USA).sfc": 0, "RetroBat/roms/snes/Echo Lagoon (USA).sfc": 0,
			"RetroBat/roms/n64/Turbo Badger (USA).z64": 0, "RetroBat/roms/n64/Gravity Orchard (USA).z64": 0,
			"RetroBat/roms/.uncompressed/Moss Engine (USA).sfc": 0,
			"RetroBat/emulators/snes9x/snes9x.exe":              0, "RetroBat/emulators/@eaDir/x.db": 0, "RetroBat/emulators/saves/a.srm": 0,
			"RetroBat/emulators/shaderCache/a.bin": 0, "RetroBat/emulators/pcsx2_bak/pcsx2.exe": 0,
		}).SystemParts(testReader(nil))
		if err != nil {
			t.Fatal(err)
		}
		has(t, pt, []string{"emulator RetroBat/emulators/snes9x", "emulator RetroBat/emulators/pcsx2_bak"},
			[]string{"@eaDir", "emulators/saves", "shaderCache", ".uncompressed"})
		for _, sp := range pt.Systems {
			if Hidden(sp.OwnName()) {
				t.Errorf("system %q", sp.Name)
			}
		}
	})

	// the games in the emulators folder (RetroArch's roms): the systems still have them
	t.Run("games in the emulators folder", func(t *testing.T) {
		pt, err := testBuild(t, map[string]int64{
			"Emulators/RetroArch/retroarch.exe": 0, "Emulators/RetroArch/roms/nes/Moss Engine (USA).nes": 0, "Emulators/RetroArch/roms/nes/Tide Pool (USA).nes": 0,
			"Emulators/RetroArch/roms/snes/Sky Lantern (USA).sfc": 0, "Emulators/RetroArch/roms/snes/Echo Lagoon (USA).sfc": 0,
		}).SystemParts(testReader(nil))
		if err != nil {
			t.Fatal(err)
		}
		has(t, pt, []string{"Emulators/RetroArch/roms/nes: Emulators/RetroArch/roms/nes", "Emulators/RetroArch/roms/snes: Emulators/RetroArch/roms/snes"}, nil)
	})

	// HyperSpin with no emulators folder still finds a system only RocketLauncher knows of
	t.Run("hyperspin without emulators", func(t *testing.T) {
		pt, err := testBuild(t, map[string]int64{
			"Arcade/HyperSpin.exe": 0, "Arcade/Databases/Main Menu/Main Menu.xml": 0,
			"Arcade/Databases/Nintendo 64/Nintendo 64.xml": 0, "Arcade/Nintendo 64/Roms/Turbo Badger (USA).z64": 0, "Arcade/Nintendo 64/Roms/Gravity Orchard (USA).z64": 0,
			"Arcade/Databases/Sega CD/Sega CD.xml": 0, "Arcade/Sega CD/Roms/Dune Rider (USA).chd": 0, "Arcade/Sega CD/Roms/Tide Pool (USA).chd": 0,
			"Arcade/RocketLauncher/RocketLauncher.exe": 0, "Arcade/Databases/Taito Type X/Taito Type X.xml": 0,
			"Arcade/RocketLauncher/Settings/Taito Type X/Emulators.ini":    0,
			"Arcade/RocketLauncher/Taito Type X/Games/Neon Drift/game.exe": 0, "Arcade/RocketLauncher/Taito Type X/Games/Steel Comet/game.exe": 0,
		}).SystemParts(testReader(map[string]string{
			"Arcade/RocketLauncher/Settings/Taito Type X/Emulators.ini": "[ROMS]\nDefault_Emulator=PCLauncher\nRom_Path=.\\Taito Type X\\Games\n",
		}))
		if err != nil {
			t.Fatal(err)
		}
		has(t, pt, []string{"Arcade/RocketLauncher/Taito Type X/Games: "}, nil)
	})

	// a system with a tag in its name uses its system's BIOS too
	t.Run("tagged system", func(t *testing.T) {
		pt, err := testBuild(t, map[string]int64{
			"LaunchBox/LaunchBox.exe": 0, "LaunchBox/Data/Platforms.xml": 0,
			"LaunchBox/Games/Sony Playstation/Pixel Harbor (USA).chd": 0, "LaunchBox/Games/Sony Playstation/Echo Lagoon (USA).chd": 0,
			"LaunchBox/Games/Sony Playstation (Translations)/Tide Pool (Japan) [T-En].chd": 0, "LaunchBox/Games/Sony Playstation (Translations)/Moss Engine (Japan) [T-En].chd": 0,
			"LaunchBox/Emulators/DuckStation/duckstation.exe": 0, "LaunchBox/BIOS/scph5501.bin": 5,
		}).SystemParts(testReader(nil))
		if err != nil {
			t.Fatal(err)
		}
		has(t, pt, []string{"bios LaunchBox/BIOS/scph5501.bin (5 bytes): LaunchBox/Games/Sony Playstation, LaunchBox/Games/Sony Playstation (Translations)"}, nil)
	})
}

// What's named for a system with no games here (its roms folder of nothing but art, its theme
// folder, saves and decorations) is a tick of its own, not part of every pick.
func TestPartsNoGames(t *testing.T) {
	line := func(pt *Parts) string {
		for _, l := range strings.Split(partsOf(pt), "\n") {
			if strings.HasPrefix(l, "no games") {
				return l
			}
		}
		return ""
	}
	t.Run("retrobat", func(t *testing.T) {
		es := "RetroBat/emulationstation/.emulationstation/"
		pt, err := testBuild(t, map[string]int64{
			"RetroBat/retrobat.exe": 0, es + "es_systems.cfg": 0,
			"RetroBat/roms/psx/Pixel Harbor (USA).chd": 0, "RetroBat/roms/psx/Echo Lagoon (USA).chd": 0, "RetroBat/roms/psx/images/Pixel Harbor.png": 0,
			"RetroBat/roms/n64/Turbo Badger (USA).z64": 0, "RetroBat/roms/n64/Gravity Orchard (USA).z64": 0,
			// scraped art for a system whose games aren't in the build
			"RetroBat/roms/3ds/images/Sky Lantern.png": 0, "RetroBat/roms/3ds/videos/Sky Lantern.mp4": 0, "RetroBat/roms/3ds/gamelist.xml": 0,
			// games of a system the layout doesn't show: still with every pick
			"RetroBat/roms/ports/Quest/quest.exe": 0,
			es + "themes/Carbon/theme.xml":        0, es + "themes/Carbon/psx/logo.svg": 0, es + "themes/Carbon/n64/logo.svg": 0,
			es + "themes/Carbon/3ds/logo.svg": 0, es + "themes/Carbon/x68000/logo.svg": 0, es + "themes/Carbon/_inc/font.ttf": 0,
			"RetroBat/emulators/retroarch/retroarch.exe": 0,
		}).SystemParts(testReader(map[string]string{
			es + "es_systems.cfg": `<systemList><system><name>psx</name><path>~\..\roms\psx</path></system><system><name>n64</name></system>
<system><name>3ds</name></system><system><name>x68000</name><fullname>X68000</fullname></system></systemList>`,
		}))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := line(pt), "no games (3ds, x68000): "+es+"themes/Carbon/3ds, "+es+"themes/Carbon/x68000, RetroBat/roms/3ds"; got != want {
			t.Errorf("got  %s\nwant %s\nall:\n%s", got, want, partsOf(pt))
		}
		if !strings.Contains(partsOf(pt), "RetroBat/roms/psx: "+es+"themes/Carbon/psx, RetroBat/roms/psx") {
			t.Errorf("psx's theme folder:\n%s", partsOf(pt))
		}
	})
	t.Run("batocera", func(t *testing.T) {
		pt, err := testBuild(t, map[string]int64{
			"userdata/system/batocera.conf":            0,
			"userdata/roms/n64/Turbo Badger (USA).z64": 0, "userdata/roms/n64/Gravity Orchard (USA).z64": 0,
			"userdata/roms/psx/Pixel Harbor (USA).chd": 0, "userdata/roms/psx/Echo Lagoon (USA).chd": 0,
			// Batocera's folder for every system, with its note; one with art scraped
			"userdata/roms/gamegear/_info.txt": 0, "userdata/roms/3ds/_info.txt": 0, "userdata/roms/3ds/images/Sky Lantern.png": 0,
			"userdata/saves/psx/Pixel Harbor.srm": 0, "userdata/saves/3ds/Sky Lantern.sav": 0,
			"userdata/decorations/frame/systems/n64.png": 0, "userdata/decorations/frame/systems/psx.png": 0, "userdata/decorations/frame/systems/3ds.png": 0,
		}).SystemParts(nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := line(pt), "no games (3ds, gamegear): userdata/roms/3ds, userdata/roms/gamegear, userdata/saves/3ds, userdata/decorations/frame/systems/3ds.png"; got != want {
			t.Errorf("got  %s\nwant %s\nall:\n%s", got, want, partsOf(pt))
		}
	})
}
