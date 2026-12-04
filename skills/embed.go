// Package skills embeds the Plivo skill folders so `plivo skill install` can
// write them out without a network round-trip.
//
// Each skills/plivo-* folder is one skill: a SKILL.md and, for some, reference
// files beside it. The folders here are the source of truth. `make
// plugin-skills` copies them into plugin/skills (the Cursor, Codex and other
// plugin marketplaces) and antigravity/plivo/skills (Google Antigravity), which
// those tools read from fixed paths. Edit them here, never in the copies.
package skills

import (
	"embed"
	"fmt"
	"io/fs"
	"slices"
)

// Embedding a folder skips files whose names begin with "." or "_", so a
// reference file named that way would never ship. TestEmbeddedFilesMatchDisk
// compares the embedded set with the folders on disk.
//
//go:embed plivo-*
var embedded embed.FS

// Dirs returns the name of every embedded skill folder, sorted.
func Dirs() []string {
	entries, err := embedded.ReadDir(".")
	if err != nil {
		return nil
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	slices.Sort(dirs)
	return dirs
}

// Files returns every file of the skill folder dir, keyed by its slash-separated
// path inside the folder. The folder must hold a SKILL.md.
func Files(dir string) (map[string]string, error) {
	files := map[string]string{}
	err := fs.WalkDir(embedded, dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := embedded.ReadFile(path)
		if err != nil {
			return err
		}
		files[path[len(dir)+1:]] = string(b)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("skill %s: %w", dir, err)
	}
	if files["SKILL.md"] == "" {
		return nil, fmt.Errorf("skill %s has no SKILL.md", dir)
	}
	return files, nil
}
