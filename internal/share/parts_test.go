package share

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// testBuild: an index of these files (path -> size; 0 for 1 byte).
func testBuild(t *testing.T, files map[string]int64) *Index {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f-1.usnindex")
	b, err := NewBuilder(p)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for f := range files {
		paths = append(paths, f)
	}
	sort.Strings(paths)
	d := &Doc{SegSize: 100}
	for i, f := range paths {
		d.Files = append(d.Files, FileRec{FileID: fmt.Sprint("f", i), Path: f, Size: max(1, files[f]), Segments: []int64{int64(i)}})
	}
	if err := b.ApplyDoc(d, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(nil); err != nil {
		t.Fatal(err)
	}
	ix, err := OpenIndex(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	if err := ix.EnsureTree(nil); err != nil {
		t.Fatal(err)
	}
	return ix
}

// testReader reads files from a map, as a build's settings files.
func testReader(files map[string]string) ReadFile {
	return func(p string, max int64) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, nil
	}
}

// partsOf: each system's folders and files, and each emulator's systems, in words.
func partsOf(pt *Parts) string {
	var l []string
	for _, sp := range pt.Systems {
		folders := append([]string{}, sp.Folders...)
		sort.Strings(folders)
		l = append(l, sp.Folder+": "+strings.Join(append(folders, sp.Paths...), ", "))
	}
	sort.Strings(l)
	for _, e := range pt.Emulators {
		also := ""
		if len(e.Also) > 0 {
			also = " (also " + strings.Join(e.Also, ", ") + ")"
		}
		runs := ""
		if len(e.Runs) > 0 {
			runs = " (runs " + strings.Join(e.Runs, ", ") + ")"
		}
		l = append(l, strings.Join(strings.Fields("emulator "+e.Folder+": "+strings.Join(e.Systems, ", ")+runs+also), " "))
	}
	for _, x := range pt.Extras {
		l = append(l, "extra "+x.Folder)
	}
	if ng := pt.NoGames; ng.Files > 0 || len(ng.Folders) > 0 {
		l = append(l, fmt.Sprintf("no games (%s): %s", strings.Join(ng.Names, ", "), strings.Join(append(append([]string{}, ng.Folders...), ng.Paths...), ", ")))
	}
	var bios []string
	for _, b := range pt.Bios {
		sys := append([]string{}, b.Systems...)
		sort.Strings(sys)
		bios = append(bios, fmt.Sprintf("bios %s (%d bytes): %s", b.Path, b.Size, strings.Join(sys, ", ")))
	}
	sort.Strings(bios)
	return strings.Join(append(l, bios...), "\n")
}

func checkParts(t *testing.T, pt *Parts, frontend, base, emuDir, want string) {
	t.Helper()
	if pt == nil {
		t.Fatal("no parts")
	}
	if pt.Frontend != frontend || pt.Base != base || pt.EmuDir != emuDir {
		t.Errorf("front-end %q in %q, emulators in %q; want %q in %q, %q", pt.Frontend, pt.Base, pt.EmuDir, frontend, base, emuDir)
	}
	if got := partsOf(pt); got != strings.TrimSpace(want) {
		t.Errorf("parts:\n%s\nwant:\n%s", got, strings.TrimSpace(want))
	}
}

const big = 20e9 // a big folder's file: 10 GB and up are offered on their own

// LaunchBox: a platform named otherwise than its games folder ("Arcade (MAME)", Games\Arcade)
// keeps its artwork; the emulators each platform uses, and its default, come from
// Data/Emulators.xml (one a platform with its games in the emulator's folder uses, by that
// name); a big collection beside LaunchBox gets its own tick, a folder named like a system
// deep in it isn't one.
func TestPartsLaunchBox(t *testing.T) {
	ix := testBuild(t, map[string]int64{
		"LaunchBox/LaunchBox.exe": 0, "LaunchBox/Data/Platforms.xml": 0, "LaunchBox/Data/Emulators.xml": 0,
		"LaunchBox/Data/Platforms/Arcade (MAME).xml": 0, "LaunchBox/Data/Platforms/Nintendo 64.xml": 0,
		"LaunchBox/Games/Arcade/rallyx.zip": 0, "LaunchBox/Games/Arcade/digdug.zip": 0, "LaunchBox/Games/Nintendo 64/Turbo Badger (USA).z64": 0,
		"LaunchBox/Images/Arcade (MAME)/Box - Front/rallyx.png": 0, "LaunchBox/Images/Nintendo 64/Box - Front/Turbo Badger.png": 0,
		"LaunchBox/Videos/Arcade (MAME)/rallyx.mp4": 0, "LaunchBox/Videos/Nintendo 64/Turbo Badger.mp4": 0,
		"LaunchBox/Emulators/MAME/mame.exe": 0, "LaunchBox/Emulators/Mupen64Plus/mupen64plus.exe": 0, "LaunchBox/Emulators/Other/other.exe": 0,
		"TeknoParrot/Games/Speed Gremlin/game.exe": big, "TeknoParrot/Games/Speed Gremlin/script/arcade/talk.bin": 0, "TeknoParrot/GamesNotAdded/Fist Circuit/game.exe": big * 3 / 4, "TeknoParrot/Emulator/tp.exe": 0,
	})
	pt, err := ix.SystemParts(testReader(map[string]string{
		"LaunchBox/Data/Platforms.xml": `<LaunchBox><Platform><Name>Arcade (MAME)</Name><Folder>Games\Arcade</Folder></Platform>
<Platform><Name>Nintendo 64</Name><Folder></Folder></Platform><PlatformFolder><MediaType>Video</MediaType><FolderPath>Videos\Arcade (MAME)</FolderPath><Platform>Arcade (MAME)</Platform></PlatformFolder></LaunchBox>`,
		"LaunchBox/Data/Emulators.xml": `<LaunchBox><Emulator><ID>e1</ID><ApplicationPath>Emulators\MAME\mame.exe</ApplicationPath></Emulator>
<Emulator><ID>e2</ID><ApplicationPath>..\LaunchBox\Emulators\Mupen64Plus\mupen64plus.exe</ApplicationPath></Emulator>
<Emulator><ID>e3</ID><ApplicationPath>Emulators\Other\other.exe</ApplicationPath></Emulator>
<EmulatorPlatform><Emulator>e1</Emulator><Platform>Arcade (MAME)</Platform><Default>true</Default></EmulatorPlatform>
<EmulatorPlatform><Emulator>e2</Emulator><Platform>Nintendo 64</Platform></EmulatorPlatform>
<EmulatorPlatform><Emulator>e3</Emulator><Platform>Sega Model 2</Platform></EmulatorPlatform></LaunchBox>`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	checkParts(t, pt, LaunchBox, "LaunchBox", "LaunchBox/Emulators", `
LaunchBox/Games/Arcade: LaunchBox/Games/Arcade, LaunchBox/Images/Arcade (MAME), LaunchBox/Videos/Arcade (MAME), LaunchBox/Data/Platforms/Arcade (MAME).xml
LaunchBox/Games/Nintendo 64: LaunchBox/Games/Nintendo 64, LaunchBox/Images/Nintendo 64, LaunchBox/Videos/Nintendo 64, LaunchBox/Data/Platforms/Nintendo 64.xml
emulator LaunchBox/Emulators/MAME: LaunchBox/Games/Arcade (runs LaunchBox/Games/Arcade)
emulator LaunchBox/Emulators/Mupen64Plus: LaunchBox/Games/Nintendo 64
emulator LaunchBox/Emulators/Other: (also Sega Model 2)
extra TeknoParrot/Games
extra TeknoParrot/GamesNotAdded`)
	if !pt.UsesKnown {
		t.Error("the emulators' systems are known")
	}
}

// RetroBat: es_systems.cfg says which emulators each system uses ("libretro" is RetroArch);
// an emulator holding a system's games (rpcs3) goes with that system. BIOS files go with the
// systems that use them: one known by its name with its system (and the others it serves:
// the Neo Geo BIOS with the arcade systems), an emulator's folder in the BIOS folder with
// the systems it runs (Dreamcast's with NAOMI), less the big folders in it; not one that's
// for a system the build hasn't got (PCSX2's), or for nothing it can tell.
func TestPartsRetroBat(t *testing.T) {
	ix := testBuild(t, map[string]int64{
		"RetroBat/retrobat.exe": 0, "RetroBat/emulationstation/.emulationstation/es_systems.cfg": 0,
		"RetroBat/roms/psx/Pixel Harbor (USA).chd": 0, "RetroBat/roms/psx/images/Pixel Harbor.png": 0, "RetroBat/roms/psx/gamelist.xml": 0,
		"RetroBat/roms/ps3/Cloud Pilot.ps3/PS3_GAME/EBOOT.BIN": 0, "RetroBat/roms/gamecube/Echo Lagoon.rvz": 0,
		"RetroBat/roms/mame/rallyx.zip": 0, "RetroBat/roms/neogeo/kof98.zip": 0, "RetroBat/roms/naomi/ggx.zip": 0, "RetroBat/roms/n64/Turbo Badger (USA).z64": 0,
		"RetroBat/bios/scph5501.bin": 5, "RetroBat/bios/neogeo.zip": 7, "RetroBat/bios/bios_md.bin": 0, "RetroBat/bios/readme.txt": 0,
		"RetroBat/bios/mame/samples/rallyx.zip": 11, "RetroBat/bios/dc/dc_boot.bin": 13, "RetroBat/bios/Machines/MSX/config.ini": 0,
		"RetroBat/saves/psx/Pixel Harbor.srm": 0, "RetroBat/saves/gamecube/card.raw": 0,
		"RetroBat/emulators/retroarch/retroarch.exe": 0, "RetroBat/emulators/rpcs3/dev_hdd0/game/BLUS0/EBOOT.BIN": big,
		"RetroBat/emulators/dolphin-emu/Dolphin.exe": 0, "RetroBat/emulators/unused/unused.exe": 0,
		"RetroBat/bios/scph.bin": 0,
		// in the BIOS folder, the texture packs are ticks of their own; the BIOS files beside
		// them (and in a folder that holds one) go with any pick
		"RetroBat/bios/pcsx2/bios/ps2-0230a.bin": 0, "RetroBat/bios/pcsx2/textures/SLUS-00001/a.dds": big * 2,
		"RetroBat/bios/Mupen64plus/IPL_JAP.n64": 0, "RetroBat/bios/Mupen64plus/hires_texture/pack.htc": big,
		"RetroBat/bios/dolphin-emu/Sys/GC/USA/IPL.bin": 0, "RetroBat/bios/ps2hdd/scph39001.bin": 0,
		// a small pack doesn't make hires_texture a BIOS folder; a folder that's mostly one big
		// file but holds a BIOS known by name stays
		"RetroBat/bios/Mupen64plus/hires_texture/small.hts": 79e6, "RetroBat/bios/ps2hdd/hdd.raw": big,
	})
	pt, err := ix.SystemParts(testReader(map[string]string{
		"RetroBat/emulationstation/.emulationstation/es_systems.cfg": `<?xml version="1.0"?><systemList>
<system><name>psx</name><path>~\..\roms\psx</path><emulators><emulator name="libretro"><cores><core>swanstation</core></cores></emulator><emulator name="duckstation"/></emulators></system>
<system><name>ps3</name><path>~\..\roms\ps3</path><emulators><emulator name="rpcs3"/></emulators></system>
<system><name>gamecube</name><path>~\..\roms\gamecube</path><emulators><emulator name="dolphin"/><emulator name="libretro"/></emulators></system>
</systemList>`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	checkParts(t, pt, RetroBat, "RetroBat", "RetroBat/emulators", `
RetroBat/roms/gamecube: RetroBat/roms/gamecube, RetroBat/saves/gamecube
RetroBat/roms/mame: RetroBat/roms/mame
RetroBat/roms/n64: RetroBat/roms/n64
RetroBat/roms/naomi: RetroBat/roms/naomi
RetroBat/roms/neogeo: RetroBat/roms/neogeo
RetroBat/roms/ps3: RetroBat/roms/ps3
RetroBat/roms/psx: RetroBat/roms/psx, RetroBat/saves/psx
emulator RetroBat/emulators/dolphin-emu: RetroBat/roms/gamecube (runs RetroBat/roms/gamecube)
emulator RetroBat/emulators/retroarch: RetroBat/roms/gamecube, RetroBat/roms/psx (runs RetroBat/roms/psx)
emulator RetroBat/emulators/rpcs3: RetroBat/roms/ps3 (runs RetroBat/roms/ps3)
emulator RetroBat/emulators/unused:
extra RetroBat/bios/pcsx2/textures
extra RetroBat/bios/Mupen64plus/hires_texture
bios RetroBat/bios/Mupen64plus (1 bytes): RetroBat/roms/n64
bios RetroBat/bios/dc (13 bytes): RetroBat/roms/naomi
bios RetroBat/bios/dolphin-emu (1 bytes): RetroBat/roms/gamecube
bios RetroBat/bios/mame (11 bytes): RetroBat/roms/mame, RetroBat/roms/naomi, RetroBat/roms/neogeo
bios RetroBat/bios/neogeo.zip (7 bytes): RetroBat/roms/mame, RetroBat/roms/naomi, RetroBat/roms/neogeo
bios RetroBat/bios/scph5501.bin (5 bytes): RetroBat/roms/psx`)
}

// HyperSpin: a folder per system with its games in Roms, named as in Databases (a folder of
// adventure games whose names look like systems isn't the games folder); its databases,
// media and RocketLauncher's settings and media go with it; RocketLauncher says which
// emulators each uses.
//   - A folder named otherwise for the same system is its (Amiga CD32); games in a folder
//     holding all of the system's are there (Sega CD's CDImages), not in one game's.
//   - RocketLauncher's settings are found in any case (MAME's for Arcade/Mame). Where it
//     keeps a system's games (Rom_Path) makes a wheel of another's games another name for it
//     (Capcom Classics), and a folder of no system's a system (Taito Type X's games in
//     RocketLauncher); not one in the emulators or the media (a wheel of videos).
func TestPartsHyperSpin(t *testing.T) {
	files := map[string]int64{
		"Arcade/HyperSpin.exe": 0, "Arcade/Databases/Main Menu/Main Menu.xml": 0,
		"Arcade/Databases/Nintendo 64/Nintendo 64.xml": 0, "Arcade/Databases/Sony Playstation 2/Sony Playstation 2.xml": 0,
		"Arcade/Databases/ScummVM/ScummVM.xml":           0,
		"Arcade/Nintendo 64/Roms/Turbo Badger (USA).z64": 0, "Arcade/Nintendo 64/Roms/Gravity Orchard (USA).z64": 0,
		"Arcade/Sony Playstation 2/Roms/Cloud Pilot (USA).iso": 0, "Arcade/Sony Playstation 2/Roms/Echo Lagoon (USA).iso": 0,
		"Arcade/Media/Nintendo 64/Images/Wheel/Turbo Badger (USA).png": 0, "Arcade/Media/Sony Playstation 2/Video/Cloud Pilot (USA).mp4": 0,
		"Arcade/Media/Main Menu/Images/Wheel/Nintendo 64.png": 0, "Arcade/Media/Main Menu/Images/Wheel/Sony Playstation 2.png": 0,
		// the main menu's video of each system goes with it; one of a menu with no games here doesn't come with every pick
		"Arcade/Media/Main Menu/Video/Nintendo 64.mp4": 0, "Arcade/Media/Main Menu/Video/Old Adverts.mp4": 0, "Arcade/Media/Main Menu/Video/Sony Playstation 2.mp4": 0,
		"Arcade/Media/Main Menu/Video/Override Transitions/a.mp4": 0, "Arcade/Media/Main Menu/Sound/Wheel Click.mp3": 0,
		"Arcade/Media/Main Menu/Video/default.mp4": 0, // HyperSpin's own: no system's, and not one with no games here
		"Arcade/RocketLauncher/RocketLauncher.exe": 0, "Arcade/RocketLauncher/Settings/Global Emulators.ini": 0,
		"Arcade/RocketLauncher/Settings/Nintendo 64/Emulators.ini": 0, "Arcade/RocketLauncher/Settings/Sony Playstation 2/Emulators.ini": 0,
		"Arcade/RocketLauncher/Media/Bezels/Nintendo 64/bezel.png": 0, "Arcade/RocketLauncher/Media/Bezels/Sony Playstation 2/bezel.png": 0,
		"Arcade/Emulators/RetroArch/retroarch.exe": 0, "Arcade/Emulators/PCSX2/pcsx2.exe": 0, "Arcade/Emulators/ScummVM/scummvm.exe": 0,

		"Arcade/Databases/Commodore Amiga CD32/Commodore Amiga CD32.xml": 0, "Arcade/Media/Commodore Amiga CD32/Video/Sky Lantern (Europe).mp4": 0,
		"Arcade/Amiga CD32/roms/Sky Lantern (Europe).iso": 0, "Arcade/Amiga CD32/roms/Moss Engine (Europe).iso": 0,
		"Arcade/Databases/Sega CD/Sega CD.xml": 0, "Arcade/Sega CD/CDImages/Dune Rider (USA).chd": 0, "Arcade/Sega CD/CDImages/Tide Pool (USA).chd": 0,
		"Arcade/Databases/Taito Type X2/Taito Type X2.xml": 0, "Arcade/Taito Type X2/Brawl Kings/game.exe": 0, "Arcade/Taito Type X2/Brawl Kings/data.bin": 0,

		"Arcade/Databases/MAME/MAME.xml": 0, "Arcade/Mame/roms/rallyx.zip": 0, "Arcade/Mame/roms/digdug.zip": 0,
		"Arcade/Media/MAME/Images/Wheel/rallyx.png": 0, "Arcade/RocketLauncher/Settings/MAME/Emulators.ini": 0, "Arcade/Emulators/MAME/mame.exe": 0,
		"Arcade/Databases/Capcom Classics/Capcom Classics.xml": 0, "Arcade/Media/Capcom Classics/Images/Wheel/digdug.png": 0,
		"Arcade/RocketLauncher/Settings/Capcom Classics/Emulators.ini": 0, "Arcade/Databases/Taito Type X/Taito Type X.xml": 0,
		"Arcade/RocketLauncher/Settings/Taito Type X/Emulators.ini": 0, "Arcade/Emulators/PCLauncher/PCLauncher.exe": 0,
		"Arcade/RocketLauncher/Taito Type X/Games/Neon Drift/game.exe": 0, "Arcade/RocketLauncher/Taito Type X/Games/Steel Comet/game.exe": 0,
		"Arcade/Databases/Old Adverts/Old Adverts.xml": 0, "Arcade/RocketLauncher/Settings/Old Adverts/Emulators.ini": 0,
		"Arcade/Media/Old Adverts/Video/Advert 1.flv": 0, "Arcade/Media/Old Adverts/Video/Advert 2.flv": 0,
		"Arcade/Databases/Game Pocket/Game Pocket.xml": 0, "Arcade/RocketLauncher/Settings/Game Pocket/Emulators.ini": 0,
		"Arcade/Emulators/RetroArch/downloads/pocket1.zip": 0, "Arcade/Emulators/RetroArch/downloads/pocket2.zip": 0,
	}
	for i := 0; i < 6; i++ { // adventure games, each in a folder named like "(CD DOS)"
		files[fmt.Sprintf("Arcade/ScummVM/roms/Quest %d (CD DOS)/data%d.%03d", i, i, i)] = 0
	}
	ix := testBuild(t, files)
	sys, err := ix.Inside()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range sys {
		got = append(got, fmt.Sprintf("%s: %s, %d", s.Name, s.Folder, s.Games))
	}
	sort.Strings(got)
	if want := `Amiga CD32: Arcade/Amiga CD32/roms, 2
MAME: Arcade/Mame/roms, 2
Mega CD / Sega CD: Arcade/Sega CD/CDImages, 2
Nintendo 64: Arcade/Nintendo 64/Roms, 2
PlayStation 2: Arcade/Sony Playstation 2/Roms, 2
ScummVM: Arcade/ScummVM/roms, 6
Taito Type X2: Arcade/Taito Type X2, 1`; strings.Join(got, "\n") != want {
		t.Errorf("systems:\n%s\nwant:\n%s", strings.Join(got, "\n"), want)
	}
	pt, err := ix.SystemParts(testReader(map[string]string{
		"Arcade/RocketLauncher/Settings/Global Emulators.ini":             "\xef\xbb\xbf[PCSX2]\r\nEmu_Path=..\\Emulators\\PCSX2\\pcsx2.exe\r\n[RetroArch]\nEmu_Path=..\\Emulators\\RetroArch\\retroarch.exe\n[PCLauncher]\nEmu_Path=..\\Emulators\\PCLauncher\\PCLauncher.exe\n",
		"Arcade/RocketLauncher/Settings/Nintendo 64/Emulators.ini":        "[ROMS]\nDefault_Emulator=RetroArch\nRom_Path=..\\Nintendo 64\\Roms\n",
		"Arcade/RocketLauncher/Settings/Sony Playstation 2/Emulators.ini": "[ROMS]\nDefault_Emulator=PCSX2\n; a comment\n",
		"Arcade/RocketLauncher/Settings/MAME/Emulators.ini":               "[ROMS]\nDefault_Emulator=MAME\nRom_Path=..\\Mame\\roms\n[MAME]\nEmu_Path=..\\Emulators\\MAME\\mame.exe\n",
		"Arcade/RocketLauncher/Settings/Capcom Classics/Emulators.ini":    "[ROMS]\nDefault_Emulator=MAME\nRom_Path=..\\MAME\\roms\n",
		"Arcade/RocketLauncher/Settings/Taito Type X/Emulators.ini":       "[ROMS]\nDefault_Emulator=PCLauncher\nRom_Path=.\\Taito Type X\\Games\n",
		"Arcade/RocketLauncher/Settings/Old Adverts/Emulators.ini":        "[ROMS]\nDefault_Emulator=PCLauncher\nRom_Path=..\\Media\\Old Adverts\\Video\n",
		"Arcade/RocketLauncher/Settings/Game Pocket/Emulators.ini":        "[ROMS]\nDefault_Emulator=RetroArch\nRom_Path=..\\emulators\\RetroArch\\downloads\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	checkParts(t, pt, HyperSpin, "Arcade", "Arcade/Emulators", `
Arcade/Amiga CD32/roms: Arcade/Amiga CD32, Arcade/Databases/Commodore Amiga CD32, Arcade/Media/Commodore Amiga CD32
Arcade/Mame/roms: Arcade/Databases/Capcom Classics, Arcade/Databases/MAME, Arcade/Mame, Arcade/Media/Capcom Classics, Arcade/Media/MAME, Arcade/RocketLauncher/Settings/Capcom Classics, Arcade/RocketLauncher/Settings/MAME
Arcade/Nintendo 64/Roms: Arcade/Databases/Nintendo 64, Arcade/Media/Nintendo 64, Arcade/Nintendo 64, Arcade/RocketLauncher/Media/Bezels/Nintendo 64, Arcade/RocketLauncher/Settings/Nintendo 64, Arcade/Media/Main Menu/Images/Wheel/Nintendo 64.png, Arcade/Media/Main Menu/Video/Nintendo 64.mp4
Arcade/RocketLauncher/Taito Type X/Games: Arcade/Databases/Taito Type X, Arcade/RocketLauncher/Settings/Taito Type X, Arcade/RocketLauncher/Taito Type X
Arcade/ScummVM/roms: Arcade/Databases/ScummVM, Arcade/ScummVM
Arcade/Sega CD/CDImages: Arcade/Databases/Sega CD, Arcade/Sega CD
Arcade/Sony Playstation 2/Roms: Arcade/Databases/Sony Playstation 2, Arcade/Media/Sony Playstation 2, Arcade/RocketLauncher/Media/Bezels/Sony Playstation 2, Arcade/RocketLauncher/Settings/Sony Playstation 2, Arcade/Sony Playstation 2, Arcade/Media/Main Menu/Images/Wheel/Sony Playstation 2.png, Arcade/Media/Main Menu/Video/Sony Playstation 2.mp4
Arcade/Taito Type X2: Arcade/Databases/Taito Type X2, Arcade/Taito Type X2
emulator Arcade/Emulators/MAME: Arcade/Mame/roms (runs Arcade/Mame/roms)
emulator Arcade/Emulators/PCLauncher: Arcade/RocketLauncher/Taito Type X/Games (runs Arcade/RocketLauncher/Taito Type X/Games)
emulator Arcade/Emulators/PCSX2: Arcade/Sony Playstation 2/Roms (runs Arcade/Sony Playstation 2/Roms)
emulator Arcade/Emulators/RetroArch: Arcade/Nintendo 64/Roms (runs Arcade/Nintendo 64/Roms)
emulator Arcade/Emulators/ScummVM:
no games (Old Adverts, Game Pocket): Arcade/Databases/Game Pocket, Arcade/Databases/Old Adverts, Arcade/Media/Old Adverts, Arcade/RocketLauncher/Settings/Game Pocket, Arcade/RocketLauncher/Settings/Old Adverts, Arcade/Media/Main Menu/Video/Old Adverts.mp4`)
}

// Batocera: roms and saves per system, the emulators part of Batocera itself.
func TestPartsBatocera(t *testing.T) {
	ix := testBuild(t, map[string]int64{
		"userdata/system/batocera.conf": 0, "userdata/bios/scph.bin": 0, "userdata/themes/clean/theme.xml": 0,
		"userdata/roms/n64/Turbo Badger (USA).z64": 0, "userdata/roms/n64/gamelist.xml": 0, "userdata/roms/n64/images/Turbo Badger.png": 0,
		"userdata/roms/psx/Pixel Harbor (USA).chd": 0, "userdata/saves/psx/Pixel Harbor.srm": 0, "userdata/saves/n64/Turbo Badger.eep": 0,
		"userdata/decorations/frame/systems/n64.png": 0, "userdata/decorations/frame/systems/psx.png": 0,
	})
	pt, err := ix.SystemParts(nil)
	if err != nil {
		t.Fatal(err)
	}
	checkParts(t, pt, Batocera, "userdata", "", `
userdata/roms/n64: userdata/roms/n64, userdata/saves/n64, userdata/decorations/frame/systems/n64.png
userdata/roms/psx: userdata/roms/psx, userdata/saves/psx, userdata/decorations/frame/systems/psx.png`)
}

// Selected: the files at or below some folders and some files by name, the same (in the same
// order) as every file looked through one by one; a folder named like the start of another
// ("Games" and "Games2") isn't in it.
func TestSelected(t *testing.T) {
	ix := testBuild(t, map[string]int64{
		"B/Games/a.zip": 0, "B/Games/sub/b.zip": 0, "B/Games2/c.zip": 0, "B/Art/a.png": 0, "B/Art/b.png": 0,
		"B/Art/deep/c.png": 0, "B/top.txt": 0, "Other/x.bin": 0,
	})
	folders, files := []string{"B/Games", "B/Art/deep"}, []string{"B/Art/b.png", "B/top.txt", "B/none.txt"}
	got, ok, err := ix.Selected(context.Background(), folders, files)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	var names []string
	for _, f := range got {
		names = append(names, f.Path)
	}
	var want []string
	_ = ix.EachFile(func(f FileEntry) error {
		p := f.Path
		if strings.HasPrefix(p, "B/Games/") || strings.HasPrefix(p, "B/Art/deep/") || p == "B/Art/b.png" || p == "B/top.txt" {
			want = append(want, p)
		}
		return nil
	})
	if strings.Join(names, " ") != strings.Join(want, " ") || len(want) != 5 {
		t.Errorf("selected %v, want %v", names, want)
	}
}
