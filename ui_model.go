package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type uiScreen int

const (
	uiHome uiScreen = iota
	uiConfig
	uiBrowse
	uiSave
	uiSync
	uiRunning
	uiHistory
	uiRestore
	uiResult
)

type uiRow struct {
	label, detail string
	key, hash     string
	conflict      bool
}

type uiJobResult struct {
	rows    []uiRow
	err     error
	message string
}

type handheld struct {
	path, side string
	screen     uiScreen
	cursor     int
	editor     configEditor
	dir        string
	folders    []string
	result     string
	success    bool
	backTo     uiScreen
	job        <-chan uiJobResult
	jobTitle   string
	history    []uiRow
	selected   int
}

func newHandheld(path, side string) *handheld {
	h := &handheld{path: path, side: side}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		h.edit()
	}
	return h
}

func (h *handheld) show(screen uiScreen) {
	h.screen, h.cursor = screen, 0
}

func (h *handheld) report(err error, success string, backTo uiScreen) {
	h.success = err == nil
	h.result, h.backTo = success, backTo
	if err != nil {
		h.result = err.Error()
	}
	h.show(uiResult)
}

func (h *handheld) edit() {
	editor, err := openConfigEditor(h.path, h.side)
	if err != nil {
		h.report(err, "", uiHome)
		return
	}
	editor.config.Side = h.side
	if editor.config.Cores == nil {
		editor.config.Cores = map[string]Roots{}
	}
	h.editor = editor
	h.show(uiConfig)
}

func (h *handheld) fields() []uiRow {
	return []uiRow{{label: "Shared card (SD2)", detail: h.editor.config.Card}}
}

func (h *handheld) chooseFolder(path string) {
	h.editor.config.Card = path
	h.show(uiConfig)
}

func (h *handheld) browse(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		h.report(err, "", h.screen)
		return
	}
	h.folders = h.folders[:0]
	for _, entry := range entries {
		if entry.IsDir() {
			h.folders = append(h.folders, entry.Name())
		} else if entry.Type()&os.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(dir, entry.Name()))
			if err == nil && info.IsDir() {
				h.folders = append(h.folders, entry.Name())
			}
		}
	}
	h.dir = dir
	h.show(uiBrowse)
}

func (h *handheld) browseActions() []uiRow {
	rows := []uiRow{{label: "Select this folder"}}
	if h.dir != "/" {
		rows = append(rows, uiRow{label: "Go up one level"})
	}
	return rows
}

func (h *handheld) view() (string, string, []uiRow) {
	switch h.screen {
	case uiConfig:
		rows := h.fields()
		for i := range rows {
			if rows[i].detail == "" {
				rows[i].detail = "No folder selected"
			}
		}
		return "Configure", h.side, append(rows, uiRow{label: "Save configuration"})
	case uiBrowse:
		rows := h.browseActions()
		for _, folder := range h.folders {
			rows = append(rows, uiRow{label: folder})
		}
		return h.fields()[0].label, h.dir, rows
	case uiSave:
		action := "Save"
		if _, err := os.Lstat(filepath.Join(h.editor.config.Card, ".savesync-card")); os.IsNotExist(err) {
			action = "Create marker and save"
		}
		return "Confirm SD2 card?", h.editor.config.Card, []uiRow{{label: "Back"}, {label: action}}
	case uiSync:
		return "Start sync?", "Close RetroArch before continuing.", []uiRow{{label: "Back"}, {label: "Sync"}}
	case uiRunning:
		return h.jobTitle, "Wait for the sync to finish.", nil
	case uiHistory:
		if len(h.history) == 0 {
			return "Backups and conflicts", "No backups or conflicts found.", nil
		}
		return "Backups and conflicts", fmt.Sprintf("%d versions", len(h.history)), h.history
	case uiRestore:
		row := h.history[h.selected]
		message := strings.ReplaceAll(row.label, "\n", " ") + "\n" + strings.ReplaceAll(row.detail, "\n", " ") +
			"\nThe selected version becomes active. The current save is backed up if present. Close RetroArch before continuing."
		if row.conflict {
			message += " This choice resolves the conflict."
		}
		return "Restore this version?", message, []uiRow{{label: "Back"}, {label: "Restore"}}
	case uiResult:
		title := "Done"
		if !h.success {
			title = "Action failed"
		}
		return title, h.result, nil
	default:
		return "SaveSync", h.side, []uiRow{
			{label: "Configure"},
			{label: "Check configuration"},
			{label: "Sync"},
			{label: "Backups and conflicts"},
			{label: "Exit"},
		}
	}
}

func (h *handheld) checkedConfig() (Config, error) {
	var c Config
	if err := readJSON(h.path, &c); err != nil {
		return c, fmt.Errorf("configuration (%s): %w", h.path, err)
	}
	if c.Side != h.side {
		return c, fmt.Errorf("Side: configuration uses %q and the launcher uses %q. Open Configure to fix this", c.Side, h.side)
	}
	return c, validateConfig(c, true)
}

func (h *handheld) check() error {
	_, err := h.checkedConfig()
	return err
}

func (h *handheld) back() bool {
	switch h.screen {
	case uiHome:
		return true
	case uiConfig, uiSync, uiHistory:
		h.show(uiHome)
	case uiSave:
		h.show(uiConfig)
		h.cursor = len(h.fields())
	case uiBrowse:
		h.show(uiConfig)
	case uiRestore:
		h.show(uiHistory)
		h.cursor = h.selected
	case uiResult:
		if h.backTo == uiHistory {
			h.openHistory()
		} else {
			h.show(h.backTo)
		}
	}
	return false
}

func (h *handheld) activate() bool {
	switch h.screen {
	case uiHome:
		switch h.cursor {
		case 0:
			h.edit()
		case 1:
			h.scan()
		case 2:
			if err := h.check(); err != nil {
				h.report(err, "", uiHome)
			} else {
				h.show(uiSync)
			}
		case 3:
			h.openHistory()
		case 4:
			return true
		}
	case uiConfig:
		fields := h.fields()
		if h.cursor == len(fields) {
			h.show(uiSave)
			break
		}
		start := fields[0].detail
		info, err := os.Stat(start)
		if !filepath.IsAbs(start) || err != nil || !info.IsDir() {
			start = "/"
		}
		h.browse(start)
	case uiBrowse:
		switch label := h.browseActions(); {
		case h.cursor >= len(label):
			h.browse(filepath.Join(h.dir, h.folders[h.cursor-len(label)]))
		case h.cursor == 0:
			h.chooseFolder(h.dir)
		default:
			h.browse(filepath.Dir(h.dir))
		}
	case uiSave:
		if h.cursor == 0 {
			return h.back()
		}
		if err := h.saveCard(); err != nil {
			h.report(err, "", uiConfig)
		} else {
			h.scan()
		}
	case uiSync:
		if h.cursor == 0 {
			return h.back()
		}
		if err := h.check(); err != nil {
			h.report(err, "", uiHome)
			break
		}
		h.startJob("Syncing", func() uiJobResult {
			return uiJobResult{err: actionToLog(h.path, h.side, "Sync", "sync")}
		})
	case uiHistory:
		if h.cursor < len(h.history) {
			h.selected = h.cursor
			h.show(uiRestore)
		}
	case uiRestore:
		if h.cursor == 0 {
			return h.back()
		}
		if err := h.check(); err != nil {
			h.report(err, "", uiHistory)
			break
		}
		row := h.history[h.selected]
		h.startJob("Restoring", func() uiJobResult {
			return uiJobResult{err: actionToLog(h.path, h.side, "Restore", "restore", restoreArgs(row)...)}
		})
	case uiResult:
		return h.back()
	}
	return false
}

func (h *handheld) saveCard() error {
	c := &h.editor.config
	card := existingDirectory(c.Card)
	if card == "" || filepath.Dir(card) == card {
		return errors.New("select the mounted SD2 folder")
	}
	if err := validateSystemProfiles(*c); err != nil {
		return err
	}
	marker := filepath.Join(card, ".savesync-card")
	info, err := os.Lstat(marker)
	if os.IsNotExist(err) {
		f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return errors.New("the SD2 marker is not a regular file")
	}
	c.AutoDiscover = true
	c.Card = card
	return h.editor.save(h.path)
}

func (h *handheld) scan() {
	h.startJob("Scanning for saves", func() uiJobResult {
		c, err := h.checkedConfig()
		if err != nil {
			return uiJobResult{err: err}
		}
		if !c.AutoDiscover {
			return uiJobResult{message: "Configuration is valid", err: nil}
		}
		_, report, scanErr := discover(c, firmwareDiscovery(c))
		log, err := os.OpenFile(filepath.Join(filepath.Dir(h.path), "sync.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
		if err != nil {
			return uiJobResult{err: errors.Join(scanErr, err)}
		}
		_, err = fmt.Fprintf(log, "\n--- Scan ---\n%s%s\n", report.details(), report.summary())
		return uiJobResult{message: report.summary(), err: errors.Join(scanErr, err, log.Close())}
	})
}

func restoreArgs(row uiRow) []string {
	return []string{"-key", row.key, "-hash", row.hash, "-confirm"}
}

func (h *handheld) openHistory() {
	c, err := h.checkedConfig()
	if err != nil {
		h.report(err, "", uiHome)
		return
	}
	h.startJob("Loading backups", func() uiJobResult {
		rows, err := historyRows(c)
		return uiJobResult{rows: rows, err: err}
	})
}

func (h *handheld) startJob(title string, run func() uiJobResult) {
	job := make(chan uiJobResult, 1)
	h.job, h.jobTitle = job, title
	h.show(uiRunning)
	go func() { job <- run() }()
}

func (h *handheld) finishJob(result uiJobResult) {
	switch h.jobTitle {
	case "Scanning for saves":
		h.report(result.err, result.message, uiHome)
		return
	case "Restoring":
		h.report(result.err, "Restore complete. See sync.log for details.", uiHistory)
		return
	case "Loading backups":
		if result.err != nil {
			h.report(result.err, "", uiHome)
			return
		}
	}
	if result.err == nil && result.rows != nil {
		h.history = result.rows
		h.show(uiHistory)
		return
	}
	h.report(result.err, "Sync complete. See sync.log for details.", uiHome)
}

func historyRows(c Config) ([]uiRow, error) {
	m, err := loadManifest(filepath.Join(c.Card, "SaveSync", "manifest.json"))
	if err != nil {
		return nil, err
	}
	rows := []uiRow{}
	if len(m.Entries) == 0 && !c.AutoDiscover {
		return rows, nil
	}
	local, err := paths(c)
	if err != nil {
		return nil, err
	}
	for key, entry := range m.Entries {
		if local[key] == "" || entry == nil {
			continue
		}
		add := func(kind string, version Version) {
			hash := version.Hash
			if len(hash) > 8 {
				hash = hash[:8]
			}
			date := "unknown date"
			if version.Time > 0 {
				date = time.Unix(version.Time, 0).Format("02/01/2006 15:04")
			}
			rows = append(rows, uiRow{
				label:  kind + ": " + filepath.Base(local[key]),
				detail: version.Side + " · " + date + " · " + hash,
				key:    key, hash: version.Hash, conflict: kind == "Conflict",
			})
		}
		for _, version := range entry.Conflict {
			add("Conflict", version)
		}
		for _, version := range entry.Backups {
			add("Backup", version)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].label == rows[j].label {
			return rows[i].detail < rows[j].detail
		}
		return rows[i].label < rows[j].label
	})
	return rows, nil
}

func actionToLog(config, side, title, action string, extra ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logPath := filepath.Join(filepath.Dir(config), "sync.log")
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer log.Close()
	if _, err := fmt.Fprintf(log, "\n--- %s ---\n", title); err != nil {
		return err
	}
	var stderr bytes.Buffer
	args := []string{"-config", config, "-action", action, "-side", side}
	cmd := exec.Command(exe, append(args, extra...)...)
	cmd.Stdout, cmd.Stderr = log, io.MultiWriter(log, &stderr)
	if err := cmd.Run(); err != nil {
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return errors.New(message)
		}
		fmt.Fprintln(log, err)
		return err
	}
	return log.Sync()
}
