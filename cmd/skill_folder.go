package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/plivo/plivo-cli/skills"
)

// A skill is a folder: a SKILL.md, and for some skills reference files beside
// it. The helpers here work on the whole folder; a skill that is only a SKILL.md
// goes through them unchanged.

// isFolder reports whether the skill ships more than its SKILL.md.
func (s bundledSkill) isFolder() bool { return len(s.files) > 1 }

// relPaths lists the skill's files, SKILL.md first and the rest sorted.
func (s bundledSkill) relPaths() []string {
	paths := slices.Sorted(maps.Keys(s.files))
	i := slices.Index(paths, skillFileName)
	return slices.Concat([]string{skillFileName}, paths[:i], paths[i+1:])
}

// installedFiles reads, from the skill folder dir, the files s ships and the
// ones an earlier version shipped (shippedSkillFileSets), so a copy of an older
// version is read whole even after a later version dropped a file. A file the
// user added is not read: it is theirs, and it neither makes the copy edited
// nor gets replaced.
func installedFiles(s bundledSkill, dir string) map[string]string {
	got := map[string]string{}
	paths := slices.Collect(maps.Keys(s.files))
	for _, set := range shippedSkillFileSets[s.dirName] {
		paths = append(paths, set...)
	}
	for _, p := range paths {
		if _, done := got[p]; done {
			continue
		}
		switch b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p))); {
		case err == nil:
			got[p] = string(b)
		case !errors.Is(err, fs.ErrNotExist):
			// There, but unreadable: what it holds is unknown, so it is not replaced
			// as if it were missing.
			got[p] = unreadableFile
		}
	}
	return got
}

// unreadableFile stands for the content of a file that exists and cannot be read.
const unreadableFile = "\x00unreadable"

// skillCurrent reports whether got holds every file s ships at the bundled
// version, CRLF read as LF.
func skillCurrent(s bundledSkill, got map[string]string) bool {
	for p, want := range s.files {
		if g, ok := got[p]; !ok || crlfToLF(g) != crlfToLF(want) {
			return false
		}
	}
	return true
}

// skillStateIn reports the state of the copy of s in the folder dir: not
// installed without its SKILL.md, installed when every shipped file is current.
func skillStateIn(s bundledSkill, dir string) string {
	got := installedFiles(s, dir)
	if _, ok := got[skillFileName]; !ok {
		return skillStateAbsent
	}
	if skillCurrent(s, got) {
		return skillStateCurrent
	}
	return skillStateStale
}

// skillEdited reports whether the files got, found in an installed copy of s,
// hold someone's edits: one differs from the bundled file and the files of no
// version a release shipped, each taken by that version's own file set, match it.
// A file left over from another version is not an edit, and neither is a file
// that is only missing: an install or update puts it back.
func skillEdited(s bundledSkill, got map[string]string) bool {
	_, edited := skillEditedFile(s, got)
	return edited
}

// skillEditedFile is skillEdited with the file to blame: the first of the
// skill's own files, SKILL.md first, that differs from the bundled one.
func skillEditedFile(s bundledSkill, got map[string]string) (string, bool) {
	changed := ""
	for _, p := range s.relPaths() {
		if g, ok := got[p]; ok && crlfToLF(g) != crlfToLF(s.files[p]) {
			changed = p
			break
		}
	}
	if changed == "" {
		for p, g := range got { // a file left over from another version
			if _, mine := s.files[p]; !mine && crlfToLF(g) != "" {
				changed = p
				break
			}
		}
	}
	if changed == "" {
		return "", false
	}
	sets := shippedSkillFileSets[s.dirName]
	if len(sets) == 0 { // a skill that is only a SKILL.md
		sets = [][]string{slices.Collect(maps.Keys(got))}
	}
	for _, set := range sets {
		own := map[string]string{}
		for _, p := range set {
			if g, ok := got[p]; ok {
				own[p] = g
			}
		}
		if len(own) == len(set) && slices.Contains(shippedSkillHashes[s.dirName], skills.FolderDigest(own)) {
			return "", false
		}
	}
	return changed, true
}

// writeSkill puts every file s ships into the folder dir. A folder that is not
// there yet is built beside it and renamed into place, so an agent never loads
// half a skill. An existing one is written file by file, SKILL.md last: it may
// be a link npx skills made, and may hold files of the user's own, which stay.
func writeSkill(s bundledSkill, dir string) error {
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		if err := writeSkillFiles(s, dir); err != nil {
			return fmt.Errorf("%w (the folder may hold some new files and the old SKILL.md: fix the cause and run again with --force)", err)
		}
		return nil
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("create skill directory %s: %w", parent, err)
	}
	stage, err := os.MkdirTemp(parent, "."+filepath.Base(dir)+"-")
	if err != nil {
		return fmt.Errorf("create skill directory in %s: %w", parent, err)
	}
	defer func() { _ = os.RemoveAll(stage) }() // nothing is left to remove once the rename has worked
	if err := os.Chmod(stage, 0o755); err != nil {
		return fmt.Errorf("create skill directory %s: %w", stage, err)
	}
	if err := writeSkillFiles(s, stage); err != nil {
		return err
	}
	if err := os.Rename(stage, dir); err != nil {
		return fmt.Errorf("write skill to %s: %w", dir, err)
	}
	return nil
}

// writeSkillFiles writes each file s ships into dir, SKILL.md last.
func writeSkillFiles(s bundledSkill, dir string) error {
	for _, p := range slices.Backward(s.relPaths()) {
		dest := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return fmt.Errorf("create skill directory %s: %w", filepath.Dir(dest), err)
		}
		if err := os.WriteFile(dest, []byte(s.files[p]), 0o644); err != nil {
			return fmt.Errorf("write skill to %s: %w", dest, err)
		}
	}
	return nil
}

// skillPaths lists what an install of s into dir writes to or through: the
// folder and each file. A link anywhere between them is found from a file, as
// resolvesInside looks at the nearest part of a path that exists.
func skillPaths(s bundledSkill, dir string) []string {
	paths := []string{dir}
	for _, p := range s.relPaths() {
		paths = append(paths, filepath.Join(dir, filepath.FromSlash(p)))
	}
	return paths
}

// printSkill writes a skill for --print: a SKILL.md as it is, a folder as every
// file in turn, each under a header naming it.
func printSkill(w io.Writer, s bundledSkill) error {
	if !s.isFolder() {
		_, err := fmt.Fprint(w, s.skillMD())
		return err
	}
	for i, p := range s.relPaths() {
		sep := ""
		if i > 0 {
			sep = "\n"
		}
		body := s.files[p]
		if !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
		if _, err := fmt.Fprintf(w, "%s=== %s/%s ===\n%s", sep, s.dirName, p, body); err != nil {
			return err
		}
	}
	return nil
}

// totalLines counts the lines of every file in the set.
func totalLines(files map[string]string) int {
	n := 0
	for _, c := range files {
		n += lineCount([]byte(c))
	}
	return n
}
