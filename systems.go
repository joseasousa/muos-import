package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

type SystemProfile struct {
	ROMDirectory   string
	ROMExtensions  []string
	SaveExtensions []string
}

func systemProfiles(c Config) map[string]SystemProfile {
	profiles := map[string]SystemProfile{
		"Gambatte": {ROMExtensions: []string{".gb", ".gbc"}},
		"mGBA":     {ROMExtensions: []string{".gba"}},
	}
	for core, profile := range c.Systems {
		profiles[core] = profile
	}
	return profiles
}

func configurableCores(c Config) []string {
	profiles := systemProfiles(c)
	cores := make([]string, 0, len(profiles))
	for core := range profiles {
		cores = append(cores, core)
	}
	sort.Strings(cores)
	return cores
}

func matchCore(root, path, name string, profiles map[string]SystemProfile) (string, error) {
	ext := strings.ToLower(filepath.Ext(name))
	var core string
	best, matches := -1, 0
	for candidate, profile := range profiles {
		if !slices.Contains(profile.ROMExtensions, ext) {
			continue
		}
		score := 0
		if profile.ROMDirectory != "" {
			dir := filepath.Join(root, profile.ROMDirectory)
			rel, err := filepath.Rel(dir, path)
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
			score = len(dir)
		}
		if score > best {
			core, best, matches = candidate, score, 1
		} else if score == best {
			matches++
		}
	}
	if matches > 1 {
		return "", fmt.Errorf("more than one core is configured for %s in this folder", ext)
	}
	return core, nil
}

func validateSystemProfiles(c Config) error {
	for core, profile := range c.Systems {
		field := "Systems." + core
		if core == "" || strings.ContainsAny(core, ":/\\") {
			return fmt.Errorf("%s: invalid core identifier", field)
		}
		if dir := profile.ROMDirectory; dir != "" && (!filepath.IsLocal(dir) || filepath.Clean(dir) == ".") {
			return fmt.Errorf("%s.ROMDirectory: specify a subfolder relative to ROMs", field)
		}
		if len(profile.ROMExtensions) == 0 || slices.Contains(profile.ROMExtensions, ".zip") {
			return fmt.Errorf("%s.ROMExtensions: specify the ROM extension, even inside a ZIP", field)
		}
		for _, extensions := range [][]string{profile.ROMExtensions, profile.SaveExtensions} {
			seen := map[string]bool{}
			for _, ext := range extensions {
				if len(ext) < 2 || ext[0] != '.' || strings.Trim(ext[1:], "abcdefghijklmnopqrstuvwxyz0123456789") != "" || seen[ext] {
					return fmt.Errorf("%s: invalid or duplicate extension (%q)", field, ext)
				}
				seen[ext] = true
			}
		}
		for _, ext := range profile.SaveExtensions {
			if strings.HasPrefix(ext, ".state") {
				return fmt.Errorf("%s.SaveExtensions: save states use StateProfile", field)
			}
		}
	}
	return nil
}
