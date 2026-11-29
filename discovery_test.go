package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoveredRoundTripAndRestore(t *testing.T) {
	root := t.TempDir()
	card := filepath.Join(root, "sd2")
	roms := filepath.Join(card, "ROMS")
	put(t, filepath.Join(roms, "gba", "Game.gba"), "rom", 1)
	put(t, filepath.Join(card, ".savesync-card"), "", 1)
	muos := filepath.Join(root, "sd1", "MUOS", "save", "file")
	knulli := filepath.Join(root, "userdata", "saves")
	from := filepath.Join(muos, "mGBA", "Game.srm")
	to := filepath.Join(knulli, "gba", "Game.srm")
	put(t, from, "first", 100)
	put(t, filepath.Join(muos, "mGBA", "Unknown.srm"), "unmatched", 100)
	if err := os.MkdirAll(filepath.Dir(to), 0755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "roms-alias")
	if err := os.Symlink(roms, alias); err != nil {
		t.Fatal(err)
	}
	layouts := map[string]discoveryLayout{
		"muos":   {roms: []string{roms, alias}, saves: []saveLocation{{root: muos, byCore: true}}},
		"knulli": {roms: []string{roms}, saves: []saveLocation{{root: knulli, bySystem: true}}},
	}
	resolve := func(c Config) (map[string]string, error) {
		result, _, err := discover(c, layouts[c.Side])
		return result, err
	}
	a := Config{Card: card, Side: "muos", AutoDiscover: true}
	b := Config{Card: card, Side: "knulli", AutoDiscover: true}
	_, report, err := discover(a, layouts[a.Side])
	if err != nil || report.found != 1 || report.skipped != 1 || !strings.Contains(report.details(), "Unknown.srm") {
		t.Fatalf("relatório inesperado: %+v, %v", report, err)
	}
	if _, err := os.Stat(filepath.Join(card, "SaveSync")); !os.IsNotExist(err) {
		t.Fatalf("varredura escreveu no SD2: %v", err)
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatalf("varredura escreveu save: %v", err)
	}
	sync := func(c Config) {
		t.Helper()
		if err := runWithPaths(c, "sync", "", "", resolve); err != nil {
			t.Fatal(err)
		}
	}
	sync(a)
	sync(b)
	check(t, to, "first")
	put(t, to, "second", 200)
	sync(b)
	sync(a)
	check(t, from, "second")

	put(t, filepath.Join(roms, "gba", "other", "Game.gba"), "different ROM", 1)
	_, report, err = discover(a, layouts[a.Side])
	if err != nil || !strings.Contains(report.details(), "ambiguous match") {
		t.Fatalf("colisão não relatada: %+v, %v", report, err)
	}
	key := ".gba:" + hashBytes([]byte("rom")) + ":mGBA.srm"
	first := hashBytes([]byte("first"))
	if err := runWithPaths(a, "restore", key, first, resolve); err == nil {
		t.Fatal("restaurou sobre um destino ambíguo")
	}
	check(t, from, "second")
	if err := os.Remove(filepath.Join(roms, "gba", "other", "Game.gba")); err != nil {
		t.Fatal(err)
	}
	if err := runWithPaths(a, "restore", key, first, resolve); err != nil {
		t.Fatal(err)
	}
	check(t, from, "first")
	check(t, filepath.Join(card, "SaveSync", "objects", hashBytes([]byte("second"))), "second")
}

func TestSaveCardConfirmationPreservesExplicitConfig(t *testing.T) {
	root := t.TempDir()
	card := filepath.Join(root, "sd2")
	if err := os.Mkdir(card, 0755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(root, "config.json")
	c := Config{Card: card, Side: "muos", ROMs: "/legacy/roms",
		Cores: map[string]Roots{"mGBA": {Saves: "/legacy/saves"}}}
	if err := saveJSON(configPath, c); err != nil {
		t.Fatal(err)
	}
	h := newHandheld(configPath, "muos")
	h.edit()
	h.cursor = 1
	h.activate()
	_, _, rows := h.view()
	if h.screen != uiSave || h.cursor != 0 || rows[1].label != "Create marker and save" {
		t.Fatalf("confirmação inesperada: %+v", rows)
	}
	h.activate()
	if err := validateConfig(Config{Side: "muos", Card: card, AutoDiscover: true}, true); err == nil {
		t.Fatal("cartão sem marcador foi aceito após cancelamento")
	}
	if err := h.saveCard(); err != nil {
		t.Fatal(err)
	}
	var saved Config
	if err := readJSON(configPath, &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.AutoDiscover || saved.ROMs != c.ROMs || saved.Cores["mGBA"] != c.Cores["mGBA"] {
		t.Fatalf("configuração inesperada: %+v", saved)
	}
	if err := validateConfig(saved, true); err != nil {
		t.Fatal(err)
	}
}
