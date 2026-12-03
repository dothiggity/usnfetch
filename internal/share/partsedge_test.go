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
