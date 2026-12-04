package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A skill is a folder: a SKILL.md, and for some skills reference files beside
// it. The helpers here work on the whole folder; a skill that is only a SKILL.md
// goes through them unchanged.

// relPaths lists the skill's files, SKILL.md first and the rest sorted.
func (s bundledSkill) relPaths() []string {
	paths := slices.Sorted(maps.Keys(s.files))
	i := slices.Index(paths, skillFileName)
	return slices.Concat([]string{skillFileName}, paths[:i], paths[i+1:])
}

// folderDigest is the digest of a skill's files. A skill that is only a
// SKILL.md digests as that file does, which keeps every hash a release
// recorded before skills had folders valid. Otherwise it is the sha256 of each
// file's path and digest, in path order. tools/skillhashes computes the same
// digest for cmd/skill_hashes.go.
func folderDigest(files map[string]string) string {
	if md, ok := files[skillFileName]; ok && len(files) == 1 {
		return skillDigest([]byte(md))
	}
	h := sha256.New()
	for _, p := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(h, "%s\x00%s\n", p, skillDigest([]byte(files[p])))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// installedFiles reads, from the skill folder dir, the files s ships that are
// there. A file the user added is not read: it is theirs, and it neither makes
// the copy edited nor gets replaced.
func installedFiles(s bundledSkill, dir string) map[string]string {
	got := map[string]string{}
	for p := range s.files {
		if b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p))); err == nil {
			got[p] = string(b)
		}
	}
	return got
}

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
// hold someone's edits: one differs from the bundled file and together they
// match no version a release shipped. A file that is only missing is not an
// edit; an install or update puts it back.
func skillEdited(s bundledSkill, got map[string]string) bool {
	changed := false
	for p, g := range got {
		changed = changed || crlfToLF(g) != crlfToLF(s.files[p])
	}
	return changed && !slices.Contains(shippedSkillHashes[s.dirName], folderDigest(got))
}

// writeSkill puts every file s ships into the folder dir. A folder that is not
// there yet is built beside it and renamed into place, so an agent never loads
// half a skill. An existing one is written file by file, SKILL.md last: it may
// be a link npx skills made, and may hold files of the user's own, which stay.
func writeSkill(s bundledSkill, dir string) error {
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return writeSkillFiles(s, dir)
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
// folder, each file, and each folder between.
func skillPaths(s bundledSkill, dir string) []string {
	paths := []string{dir}
	for _, p := range s.relPaths() {
		full := filepath.Join(dir, filepath.FromSlash(p))
		for d := filepath.Dir(full); d != dir; d = filepath.Dir(d) {
			if !slices.Contains(paths, d) {
				paths = append(paths, d)
			}
		}
		paths = append(paths, full)
	}
	return paths
}

// printSkill writes a skill for --print: a SKILL.md as it is, a folder as every
// file in turn, each under a header naming it.
func printSkill(w io.Writer, s bundledSkill) error {
	if len(s.files) == 1 {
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
