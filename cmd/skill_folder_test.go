package cmd

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/plivo/plivo-cli/internal/clierr"
)

// demoSkill is a folder skill with a nested reference, for the folder tests.
func demoSkill() bundledSkill {
	return bundledSkill{selector: "demo", dirName: "plivo-demo", summary: "demo", files: map[string]string{
		"SKILL.md":             "---\nname: plivo-demo\n---\nsee references/a.md\n",
		"references/a.md":      "alpha\n",
		"references/deep/b.md": "beta\n",
	}}
}

// installDemo installs s into root with the install flags set, and resets them.
func installDemo(t *testing.T, s bundledSkill, root string, force, dryRun bool) error {
	t.Helper()
	skillForce, dryRunFlag = force, dryRun
	t.Cleanup(func() { skillForce, dryRunFlag = false, false })
	return installSkillsIn([]bundledSkill{s}, root)
}

func writeFolderFile(t *testing.T, dir, rel, content string) string {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The same vector is in tools/skillhashes: the two digests must agree, or `skill
// update` would call every released copy of a folder skill edited.
func TestFolderDigest(t *testing.T) {
	if got := folderDigest(map[string]string{"SKILL.md": "a\n"}); got != skillDigest([]byte("a\n")) {
		t.Errorf("a skill that is only a SKILL.md must keep its single-file digest, got %s", got)
	}
	files := map[string]string{"SKILL.md": "a\n", "references/b.md": "b\n"}
	const want = "bd9ff7d3a35dc92eb80d355fbe8ac2c39f1f1eb6548708286666924da6fd9c27"
	if got := folderDigest(files); got != want {
		t.Errorf("folder digest = %s, want %s", got, want)
	}
	crlf := map[string]string{"SKILL.md": "a\r\n", "references/b.md": "b\r\n"}
	if folderDigest(crlf) != want {
		t.Error("CRLF must read as LF in a folder digest too")
	}
	if folderDigest(map[string]string{"SKILL.md": "a\n", "references/c.md": "b\n"}) == want {
		t.Error("a renamed file must change the digest")
	}
}

func TestSkillFolder_installWritesEveryFileAndLeavesNoStage(t *testing.T) {
	s, root := demoSkill(), t.TempDir()
	if err := installDemo(t, s, root, false, true); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Fatalf("--dry-run wrote %d entries", len(entries))
	}
	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, s.dirName)
	for rel, want := range s.files {
		if !fileIs(t, filepath.Join(dir, filepath.FromSlash(rel)), want) {
			t.Errorf("%s was not written as shipped", rel)
		}
	}
	if entries, _ := os.ReadDir(root); len(entries) != 1 {
		t.Errorf("the skills folder holds %d entries after the install, want only %s (a stage folder was left)", len(entries), s.dirName)
	}
	if got := skillStateIn(s, dir); got != skillStateCurrent {
		t.Errorf("state = %q, want %q", got, skillStateCurrent)
	}
}

func TestSkillFolder_editedFileIsKeptUnlessForced(t *testing.T) {
	s, root := demoSkill(), t.TempDir()
	dir := filepath.Join(root, s.dirName)
	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatal(err)
	}
	ref := writeFolderFile(t, dir, "references/a.md", "my own notes\n")
	mine := writeFolderFile(t, dir, "references/mine.md", "not part of the skill\n")

	err := installDemo(t, s, root, false, false)
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.Code != clierr.CodeDestructiveRefused {
		t.Fatalf("an edited reference file must be kept and refused, got %v", err)
	}
	if !fileIs(t, ref, "my own notes\n") {
		t.Error("the edit was overwritten without --force")
	}
	if got := skillStateIn(s, dir); got != skillStateStale {
		t.Errorf("state = %q, want %q", got, skillStateStale)
	}

	if err := installDemo(t, s, root, true, false); err != nil {
		t.Fatal(err)
	}
	if !fileIs(t, ref, s.files["references/a.md"]) {
		t.Error("--force did not replace the edited file")
	}
	if !fileIs(t, mine, "not part of the skill\n") {
		t.Error("--force removed a file the skill does not ship")
	}
}

// A user's own file in the folder is not an edit to the skill: the install and
// the update must neither refuse over it nor remove it.
func TestSkillFolder_extraFileIsKept(t *testing.T) {
	s, root := demoSkill(), t.TempDir()
	dir := filepath.Join(root, s.dirName)
	writeFolderFile(t, dir, "notes.md", "mine\n")
	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatalf("an extra file made the install refuse: %v", err)
	}
	if !fileIs(t, filepath.Join(dir, "notes.md"), "mine\n") {
		t.Error("the user's file was removed")
	}
	if got := skillStateIn(s, dir); got != skillStateCurrent {
		t.Errorf("state = %q with an extra file, want %q", got, skillStateCurrent)
	}
}

func TestSkillFolder_missingFileIsRestoredWithoutForce(t *testing.T) {
	s, root := demoSkill(), t.TempDir()
	dir := filepath.Join(root, s.dirName)
	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "references", "a.md")); err != nil {
		t.Fatal(err)
	}
	if got := skillStateIn(s, dir); got != skillStateStale {
		t.Errorf("state = %q with a file missing, want %q", got, skillStateStale)
	}
	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatalf("a missing file is not an edit: %v", err)
	}
	if !fileIs(t, filepath.Join(dir, "references", "a.md"), s.files["references/a.md"]) {
		t.Error("the missing file was not put back")
	}
}

func TestSkillFolder_releasedVersionIsReplacedWithoutForce(t *testing.T) {
	s, root := demoSkill(), t.TempDir()
	dir := filepath.Join(root, s.dirName)
	older := map[string]string{"SKILL.md": "---\nname: plivo-demo\n---\nolder\n", "references/a.md": "older alpha\n"}
	for rel, c := range older {
		writeFolderFile(t, dir, rel, c)
	}
	if err := installDemo(t, s, root, false, false); err == nil {
		t.Fatal("a copy that matches no released version must be kept")
	}
	shippedSkillHashes[s.dirName] = append(slices.Clone(shippedSkillHashes[s.dirName]), folderDigest(older))
	t.Cleanup(func() { delete(shippedSkillHashes, s.dirName) })
	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatalf("a released version must be replaced: %v", err)
	}
	if got := skillStateIn(s, dir); got != skillStateCurrent {
		t.Errorf("state = %q, want %q", got, skillStateCurrent)
	}
}

func TestSkillFolder_pathsAndGuardCoverEveryFile(t *testing.T) {
	s := demoSkill()
	dir := filepath.Join(t.TempDir(), "repo", "skills", s.dirName)
	paths := skillPaths(s, dir)
	for _, want := range []string{dir, filepath.Join(dir, "references"), filepath.Join(dir, "references", "deep"), filepath.Join(dir, "references", "deep", "b.md")} {
		if !slices.Contains(paths, want) {
			t.Errorf("skillPaths misses %s", want)
		}
	}

	repo, outside := t.TempDir(), t.TempDir()
	dir = filepath.Join(repo, ".claude", "skills", s.dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !skillWritesInside(repo, s, dir) {
		t.Fatal("a plain folder in the repository was refused")
	}
	if err := os.Symlink(outside, filepath.Join(dir, "references")); err != nil {
		t.Skipf("cannot make a symlink here: %v", err)
	}
	if skillWritesInside(repo, s, dir) {
		t.Error("a references folder that links out of the repository was allowed")
	}
	if err := projectWritesInside(repo, filepath.Join(repo, ".claude", "skills"), []bundledSkill{s}); err == nil {
		t.Error("--project wrote through a link in a reference folder")
	}
}

func TestPrintSkill(t *testing.T) {
	var single bytes.Buffer
	one := bundledSkill{dirName: "plivo-one", files: map[string]string{"SKILL.md": "only\n"}}
	if err := printSkill(&single, one); err != nil || single.String() != "only\n" {
		t.Errorf("a single-file skill must print as it is, got %q (%v)", single.String(), err)
	}

	var folder bytes.Buffer
	if err := printSkill(&folder, demoSkill()); err != nil {
		t.Fatal(err)
	}
	got := folder.String()
	order := []string{"=== plivo-demo/SKILL.md ===", "=== plivo-demo/references/a.md ===", "=== plivo-demo/references/deep/b.md ==="}
	last := -1
	for _, h := range order {
		i := strings.Index(got, h)
		if i <= last {
			t.Fatalf("header %q missing or out of order in:\n%s", h, got)
		}
		last = i
	}
	if !strings.Contains(got, "\nalpha\n\n=== plivo-demo/references/deep/b.md") {
		t.Errorf("files are not separated by a blank line:\n%s", got)
	}
}

// SKILL.md goes last, so a write that fails part way leaves the copy an agent
// loads as it was, still pointing at reference files that are all there.
func TestSkillFolder_failedWriteLeavesSkillMDAlone(t *testing.T) {
	s, root := demoSkill(), t.TempDir()
	dir := filepath.Join(root, s.dirName)
	md := writeFolderFile(t, dir, "SKILL.md", "older\n")
	writeFolderFile(t, dir, "references", "a file where the folder should be\n")
	shippedSkillHashes[s.dirName] = []string{folderDigest(map[string]string{"SKILL.md": "older\n"})}
	t.Cleanup(func() { delete(shippedSkillHashes, s.dirName) })

	if err := installDemo(t, s, root, false, false); err == nil {
		t.Fatal("the install worked although references cannot be made")
	}
	if !fileIs(t, md, "older\n") {
		t.Error("SKILL.md was replaced before the reference files were written")
	}
}
