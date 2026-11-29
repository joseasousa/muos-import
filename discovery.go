package main

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type saveLocation struct {
	root             string
	byCore, bySystem bool
}

type discoveryLayout struct {
	roms      []string
	saves     []saveLocation
	effective string
}

func firmwareDiscovery(c Config) discoveryLayout {
	var layout discoveryLayout
	var configs []string
	if c.Side == "muos" {
		layout.roms = []string{filepath.Join(c.Card, "ROMS"), "/mnt/mmc/ROMS"}
		for _, root := range []string{"/run/muos/storage/save/file", "/mnt/mmc/MUOS/save/file", filepath.Join(c.Card, "MUOS/save/file")} {
			layout.saves = append(layout.saves, saveLocation{root: root, byCore: true})
		}
		configs = []string{"/mnt/mmc/MUOS/info/config/retroarch/retroarch.cfg", "/opt/muos/config/retroarch/retroarch.cfg"}
	} else {
		layout.roms = []string{"/userdata/roms", filepath.Join(c.Card, "roms")}
		layout.saves = []saveLocation{{root: "/userdata/saves", bySystem: true}}
		configs = []string{"/userdata/system/configs/retroarch/retroarchcustom.cfg", "/userdata/system/configs/retroarch/retroarch.cfg"}
	}
	for _, path := range configs {
		location, ok := retroArchSaveLocation(path)
		if ok {
			layout.effective = location.root
			layout.saves = append([]saveLocation{location}, layout.saves...)
			break
		}
	}
	return layout
}

func retroArchSaveLocation(path string) (saveLocation, bool) {
	f, err := os.Open(path)
	if err != nil {
		return saveLocation{}, false
	}
	defer f.Close()
	values := map[string]string{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		key, value, ok := strings.Cut(s.Text(), "=")
		if ok {
			values[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	root := values["savefile_directory"]
	if s.Err() != nil || !filepath.IsAbs(root) || filepath.Dir(root) == root ||
		values["savefiles_in_content_dir"] == "true" {
		return saveLocation{}, false
	}
	return saveLocation{root: root, byCore: values["sort_savefiles_enable"] == "true",
		bySystem: values["sort_savefiles_by_content_enable"] == "true"}, true
}

type discoveryReport struct {
	found, skipped int
	reasons        map[string]int
	lines          []string
}

func (r *discoveryReport) skip(path, reason string) {
	r.skipped++
	r.reasons[reason]++
	r.lines = append(r.lines, fmt.Sprintf("Skipped %s: %s", path, reason))
}

func (r discoveryReport) details() string {
	if len(r.lines) == 0 {
		return ""
	}
	sort.Strings(r.lines)
	return strings.Join(r.lines, "\n") + "\n"
}

func (r discoveryReport) summary() string {
	reasons := make([]string, 0, len(r.reasons))
	for reason, count := range r.reasons {
		reasons = append(reasons, fmt.Sprintf("%s (%d)", reason, count))
	}
	sort.Strings(reasons)
	summary := fmt.Sprintf("%d saves found, %d skipped.", r.found, r.skipped)
	if len(reasons) > 0 {
		summary += "\n" + strings.Join(reasons, "; ") + "."
	}
	return summary + "\nSee sync.log for file paths."
}

func existingDirectory(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil && filepath.IsAbs(resolved) {
		if info, err := os.Stat(resolved); err == nil && info.IsDir() {
			return resolved
		}
	}
	return ""
}

func alreadyScanned(path string, roots []string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	for _, root := range roots {
		if other, err := os.Stat(root); err == nil && os.SameFile(info, other) {
			return true
		}
	}
	return false
}

func saveExtensions(profile SystemProfile) []string {
	if len(profile.SaveExtensions) > 0 {
		return profile.SaveExtensions
	}
	return []string{".srm", ".sav", ".rtc"}
}

func discover(c Config, layout discoveryLayout) (map[string]string, discoveryReport, error) {
	report := discoveryReport{reasons: map[string]int{}}
	profiles := systemProfiles(c)
	games := map[string][]Game{}
	type romContext struct {
		system, directory string
	}
	contexts := map[string][]romContext{}
	var scanned []string
	for _, root := range layout.roms {
		root := existingDirectory(root)
		if root == "" || alreadyScanned(root, scanned) {
			continue
		}
		scanned = append(scanned, root)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			g, err := identify(path, func(name string) (string, error) {
				return matchCore(root, path, name, profiles)
			})
			if err != nil {
				report.lines = append(report.lines, fmt.Sprintf("Skipped ROM %s: %v", path, err))
				return nil
			}
			if g.ID != "" {
				games[g.ID] = append(games[g.ID], g)
				rel, _ := filepath.Rel(root, path)
				system, _, _ := strings.Cut(rel, string(filepath.Separator))
				if system == rel {
					system = ""
				}
				contexts[g.ID] = append(contexts[g.ID], romContext{system: system, directory: filepath.Base(filepath.Dir(path))})
			}
			return nil
		})
		if err != nil {
			return nil, report, err
		}
	}
	if len(scanned) == 0 {
		return nil, report, fmt.Errorf("no ROM library found on SD2 or in the firmware")
	}

	extensions := map[string]bool{}
	for _, profile := range profiles {
		for _, ext := range saveExtensions(profile) {
			extensions[ext] = true
		}
	}
	files := map[string]bool{}
	var locations []saveLocation
	scanned = nil
	for _, location := range layout.saves {
		root := existingDirectory(location.root)
		if root == "" || alreadyScanned(root, scanned) {
			continue
		}
		scanned = append(scanned, root)
		location.root = root
		locations = append(locations, location)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type().IsRegular() && extensions[strings.ToLower(filepath.Ext(path))] {
				files[path] = true
			}
			return nil
		})
		if err != nil {
			return nil, report, err
		}
	}

	// Pair paths in both directions, so even an ambiguous ROM can reserve a
	// destination that another ROM would otherwise claim.
	claims := map[string]map[string]bool{}
	candidates := map[string]map[string]bool{}
	invalid := map[string]bool{}
	effective := existingDirectory(layout.effective)
	dirs := map[string]bool{}
	for id, list := range games {
		for i, g := range list {
			ctx := contexts[id][i]
			for _, ext := range saveExtensions(profiles[g.Core]) {
				key := id + ":" + g.Core + ext
				if len(list) != 1 {
					invalid[key] = true
				}
				if candidates[key] == nil {
					candidates[key] = map[string]bool{}
				}
				for _, loc := range locations {
					dir := loc.root
					if loc.byCore {
						dir = filepath.Join(dir, g.Core)
					}
					if loc.bySystem {
						system := ctx.system
						if loc.root == effective {
							system = ctx.directory
						}
						if system == "" {
							continue
						}
						dir = filepath.Join(dir, system)
					}
					valid, checked := dirs[dir]
					if !checked {
						valid = existingDirectory(dir) == dir
						dirs[dir] = valid
					}
					if !valid {
						continue
					}
					path := filepath.Join(dir, g.Name+ext)
					folded := strings.ToLower(path)
					if claims[folded] == nil {
						claims[folded] = map[string]bool{}
					}
					claims[folded][key] = true
					candidates[key][path] = candidates[key][path] || loc.root == effective
				}
			}
		}
	}
	fileIndex := map[string][]string{}
	for path := range files {
		name := strings.ToLower(path)
		fileIndex[name] = append(fileIndex[name], path)
	}
	result := map[string]string{}
	ignored := map[string]string{}
	for key, options := range candidates {
		var present, destinations, preferred []string
		ambiguous := invalid[key]
		for path, isEffective := range options {
			folded := strings.ToLower(path)
			if len(claims[folded]) > 1 {
				ambiguous = true
			}
			if len(fileIndex[folded]) > 1 {
				ambiguous = true
			}
			present = append(present, fileIndex[folded]...)
			if _, err := os.Lstat(path); os.IsNotExist(err) {
				destinations = append(destinations, path)
				if isEffective {
					preferred = append(preferred, path)
				}
			} else if err != nil || len(fileIndex[folded]) == 0 {
				ambiguous = true
			}
		}
		if ambiguous || len(present) > 1 {
			for _, path := range present {
				ignored[path] = "ambiguous match"
			}
			report.lines = append(report.lines, "Ambiguous destination: "+key)
		} else if len(present) == 1 {
			result[key] = present[0]
		} else if len(preferred) == 1 {
			result[key] = preferred[0]
		} else if len(destinations) == 1 && effective == "" {
			result[key] = destinations[0]
		} else {
			report.lines = append(report.lines, "No unique destination for "+key)
		}
	}
	for _, path := range result {
		if files[path] {
			report.found++
			delete(files, path)
			report.lines = append(report.lines, "Found "+path)
		}
	}
	for path := range files {
		reason := ignored[path]
		if reason == "" {
			reason = "no matching ROM for this core or system"
		}
		report.skip(path, reason)
	}

	// Only explicitly configured state roots enter the existing state pipeline.
	states := map[string]Roots{}
	for core, roots := range c.Cores {
		if roots.States != "" {
			states[core] = Roots{States: roots.States}
		}
	}
	c.Cores = states
	for key, path := range explicitPaths(c, games) {
		result[key] = path
	}
	return result, report, nil
}
