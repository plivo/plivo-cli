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
	"io"
	"io/fs"
	"strings"
)

// Embedding a folder skips files whose names begin with "." or "_", so a
// reference file named that way would never ship. TestEmbeddedFilesMatchDisk
// compares the embedded set with the folders on disk.
//
//go:embed plivo-*
var embedded embed.FS

// Files returns every file of the skill folder dir, keyed by its slash-separated
// path inside the folder. The folder must hold a SKILL.md.
func Files(dir string) (map[string]string, error) {
	sub, err := fs.Sub(embedded, dir)
	if err != nil {
		return nil, fmt.Errorf("skill %s: %w", dir, err)
	}
	files := map[string]string{}
	err = fs.WalkDir(sub, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files[path], err = readString(sub, path)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("skill %s: %w", dir, err)
	}
	if files["SKILL.md"] == "" {
		return nil, fmt.Errorf("skill %s has no SKILL.md", dir)
	}
	return files, nil
}

// readString reads a file into a string with one copy, not the two a ReadFile
// and a conversion make: every `plivo` command loads these files at start.
func readString(fsys fs.FS, path string) (string, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	var sb strings.Builder
	if fi, err := f.Stat(); err == nil {
		sb.Grow(int(fi.Size()))
	}
	_, err = io.Copy(&sb, f)
	return sb.String(), err
}
