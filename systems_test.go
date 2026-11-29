package main

import (
	"path/filepath"
	"testing"
)

func TestAdditionalSystemsSyncBothWays(t *testing.T) {
	root := t.TempDir()
	card := filepath.Join(root, "card")
	put(t, filepath.Join(card, ".savesync-card"), "", 1)
	var configs []Config
	var saves []string
	for _, side := range []string{"muos", "knulli"} {
		base := filepath.Join(root, side)
		roms, saveDir := filepath.Join(base, "roms"), filepath.Join(base, "saves")
		put(t, filepath.Join(roms, side, "Game.bin"), "rom", 1)
		configs = append(configs, Config{
			Card: card, ROMs: roms, Side: side,
			Cores: map[string]Roots{"CoreA": {Saves: saveDir}},
			Systems: map[string]SystemProfile{
				"CoreA": {ROMDirectory: side, ROMExtensions: []string{".bin"}, SaveExtensions: []string{".mcr"}},
				"CoreB": {ROMExtensions: []string{".bin"}},
			},
		})
		saves = append(saves, filepath.Join(saveDir, "Game.mcr"))
	}
	for i, payload := range []string{"muos-save", "knulli-save"} {
		put(t, saves[i], payload, int64(100+i))
		for _, c := range []Config{configs[i], configs[1-i]} {
			if err := run(c, "sync", "", ""); err != nil {
				t.Fatal(err)
			}
		}
		check(t, saves[1-i], payload)
	}
}

func TestAmbiguousSystemDoesNotSelectCore(t *testing.T) {
	root := t.TempDir()
	profiles := map[string]SystemProfile{
		"A": {ROMExtensions: []string{".bin"}},
		"B": {ROMExtensions: []string{".bin"}},
	}
	core, err := matchCore(root, filepath.Join(root, "game.bin"), "game.bin", profiles)
	if core != "" || err == nil {
		t.Fatalf("core ambíguo aceito: %q, %v", core, err)
	}
}
