package app

import "testing"

// A pick of systems downloads in tiers (Job.Order): the systems' games, then what goes with
// them, then the rest; a file in a games folder inside a folder of the next tier is a game.
func TestJobTier(t *testing.T) {
	j := &Job{Order: [][]string{{"Arcade/Mame/roms/", "RetroBat/roms/snes/"}, {"Arcade/Mame/", "RetroBat/bios/scph5501.bin", "RetroBat/emulators/retroarch/"}}}
	for p, want := range map[string]int{
		"Arcade/Mame/roms/rallyx.zip": 0, "RetroBat/roms/snes/a/b.sfc": 0, `RetroBat\roms\snes\c.sfc`: 0,
		"Arcade/Mame/artwork/x.png": 1, "RetroBat/bios/scph5501.bin": 1, "RetroBat/emulators/retroarch/retroarch.exe": 1,
		"RetroBat/roms/snes2/x.sfc": 2, "RetroBat/bios/scph5502.bin": 2, "RetroBat/retrobat.exe": 2,
	} {
		if got := j.tier(p); got != want {
			t.Errorf("%s: tier %d, want %d", p, got, want)
		}
	}
	if (&Job{}).tier("a/b") != 0 {
		t.Error("no tiers: all one")
	}
}
