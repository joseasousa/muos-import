package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestHandheldHistory(t *testing.T) {
	root := t.TempDir()
	c := Config{Side: "muos", Card: root, ROMs: filepath.Join(root, "roms"),
		Cores: map[string]Roots{"mGBA": {Saves: root}}}
	put(t, filepath.Join(root, ".savesync-card"), "", 1)
	put(t, filepath.Join(c.ROMs, "Jogo.gba"), "rom", 1)
	configPath := filepath.Join(root, "config.json")
	if err := saveJSON(configPath, c); err != nil {
		t.Fatal(err)
	}
	h := newHandheld(configPath, c.Side)
	open := func() {
		t.Helper()
		h.cursor = 3
		h.activate()
		if h.screen != uiRunning || h.job == nil {
			t.Fatal("consulta não iniciou")
		}
		result := <-h.job
		h.job = nil
		h.finishJob(result)
		if h.screen != uiHistory {
			t.Fatalf("consulta falhou: %s", h.result)
		}
	}
	open()
	if len(h.history) != 0 {
		t.Fatalf("histórico deveria estar vazio: %v", h.history)
	}
	store := filepath.Join(root, "SaveSync")
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Fatalf("consulta criou diretório de armazenamento: %v", err)
	}
	h.back()
	key := ".gba:" + hashBytes([]byte("rom")) + ":mGBA.srm"
	version := Version{Hash: hashBytes([]byte("old")), Time: 100, Side: "knulli"}
	manifest := Manifest{1, map[string]*Entry{
		key:         {Backups: []Version{version}, Conflict: map[string]Version{"knulli": version}},
		"unmatched": {Backups: []Version{version}},
	}}
	if err := saveJSON(filepath.Join(store, "manifest.json"), manifest); err != nil {
		t.Fatal(err)
	}
	open()
	if len(h.history) != 2 || h.history[0].label != "Backup: Jogo.srm" ||
		h.history[1].label != "Conflict: Jogo.srm" ||
		!strings.Contains(h.history[0].detail, version.Hash[:8]) {
		t.Fatalf("histórico inesperado: %+v", h.history)
	}
	if _, err := os.Stat(filepath.Join(root, "Jogo.srm")); !os.IsNotExist(err) {
		t.Fatalf("consulta alterou o save ativo: %v", err)
	}
	h.cursor = 1
	h.activate()
	title, message, _ := h.view()
	if h.screen != uiRestore || h.cursor != 0 || !strings.Contains(title, "Restore") ||
		!strings.Contains(message, "resolves the conflict") {
		t.Fatalf("confirmação inesperada: %q %q", title, message)
	}
	h.activate()
	if h.screen != uiHistory || h.cursor != 1 || h.job != nil {
		t.Fatal("cancelamento não retornou à versão selecionada")
	}
	row := h.history[h.cursor]
	if args := restoreArgs(row); !slices.Equal(args, []string{"-key", key, "-hash", version.Hash, "-confirm"}) {
		t.Fatalf("argumentos da restauração: %v", args)
	}
	h.jobTitle = "Restoring"
	h.finishJob(uiJobResult{err: os.ErrNotExist})
	if h.screen != uiResult || h.success {
		t.Fatal("falha da restauração não foi exibida")
	}
	manifest.Entries[key].Conflict = nil
	if err := saveJSON(filepath.Join(store, "manifest.json"), manifest); err != nil {
		t.Fatal(err)
	}
	h.back()
	result := <-h.job
	h.job = nil
	h.finishJob(result)
	if h.screen != uiHistory || len(h.history) != 1 || h.history[0].conflict {
		t.Fatalf("histórico não foi atualizado: %+v", h.history)
	}
}

func TestRestoreConflictPreservesActiveSave(t *testing.T) {
	for _, side := range []string{"muos", "knulli"} {
		t.Run(side, func(t *testing.T) {
			root := t.TempDir()
			c := Config{Side: side, Card: root, ROMs: filepath.Join(root, "roms"),
				Cores: map[string]Roots{"mGBA": {Saves: root}}}
			put(t, filepath.Join(root, ".savesync-card"), "", 1)
			put(t, filepath.Join(c.ROMs, "Jogo.gba"), "rom", 1)
			active := filepath.Join(root, "Jogo.srm")
			put(t, active, "active", 100)
			store := filepath.Join(root, "SaveSync")
			key := ".gba:" + hashBytes([]byte("rom")) + ":mGBA.srm"
			activeHash := hashBytes([]byte("active"))
			chosen := Version{Hash: hashBytes([]byte("chosen")), Time: 100, Side: "muos"}
			put(t, filepath.Join(store, "objects", chosen.Hash), "chosen", 100)
			manifestPath := filepath.Join(store, "manifest.json")
			e := &Entry{Seen: map[string]string{}, Applied: map[string]uint64{},
				Conflict: map[string]Version{"muos": chosen}}
			if err := saveJSON(manifestPath, Manifest{1, map[string]*Entry{key: e}}); err != nil {
				t.Fatal(err)
			}
			if err := run(c, "restore", key, hashBytes([]byte("stale"))); err == nil {
				t.Fatal("uma versão desatualizada foi aceita")
			}
			check(t, active, "active")
			if err := run(c, "restore", key, chosen.Hash); err != nil {
				t.Fatal(err)
			}
			check(t, active, "chosen")
			check(t, filepath.Join(store, "objects", activeHash), "active")
			m, err := loadManifest(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			restored := m.Entries[key]
			if restored.Current.Hash != chosen.Hash || len(restored.Conflict) != 0 ||
				!slices.ContainsFunc(restored.Backups, func(v Version) bool { return v.Hash == activeHash }) {
				t.Fatalf("manifesto após restauração: %+v", restored)
			}
		})
	}
}
