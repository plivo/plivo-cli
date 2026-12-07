package cmd

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
	wantSkillFiles(t, dir, s)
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
	shipFolderVersion(t, s.dirName, older)
	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatalf("a released version must be replaced: %v", err)
	}
	if got := skillStateIn(s, dir); got != skillStateCurrent {
		t.Errorf("state = %q, want %q", got, skillStateCurrent)
	}
}

// A later version can drop a file. The copy of the version before it holds that
// file, so it is read whole, or its digest never matches and `skill update`
// would keep an untouched copy as if it were edited.
func TestSkillFolder_copyOfAVersionThatHadAFileTheNewOneDropped(t *testing.T) {
	s, root := demoSkill(), t.TempDir()
	dir := filepath.Join(root, s.dirName)
	older := map[string]string{
		"SKILL.md":          "---\nname: plivo-demo\n---\nolder\n",
		"references/a.md":   "alpha\n",
		"references/old.md": "dropped in the next version\n",
	}
	for rel, c := range older {
		writeFolderFile(t, dir, rel, c)
	}
	shipFolderVersion(t, s.dirName, older)

	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatalf("an untouched copy of the version before was refused: %v", err)
	}
	wantSkillFiles(t, dir, s)
	if !fileIs(t, filepath.Join(dir, "references", "old.md"), older["references/old.md"]) {
		t.Error("the dropped file was removed; files the skill no longer ships stay")
	}
}

// Update leaves a file the new version dropped where it is. A copy that holds
// one is still the untouched version it was: the next update must not read the
// leftover as an edit.
func TestSkillFolder_leftoverFromAnOlderVersionIsNotAnEdit(t *testing.T) {
	s, root := demoSkill(), t.TempDir()
	dir := filepath.Join(root, s.dirName)
	v1 := map[string]string{"SKILL.md": "---\nname: plivo-demo\n---\nv1\n", "references/a.md": "a1\n", "references/old.md": "only in v1\n"}
	v2 := map[string]string{"SKILL.md": "---\nname: plivo-demo\n---\nv2\n", "references/a.md": "a2\n", "references/deep/b.md": "beta\n"}
	shipFolderVersion(t, s.dirName, v1)
	shipFolderVersion(t, s.dirName, v2)
	for rel, c := range v2 { // v2 installed over v1: old.md was left behind
		writeFolderFile(t, dir, rel, c)
	}
	writeFolderFile(t, dir, "references/old.md", v1["references/old.md"])

	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatalf("an untouched v2 with a leftover v1 file was refused: %v", err)
	}
	wantSkillFiles(t, dir, s)

	writeFolderFile(t, dir, "references/a.md", "my notes\n") // a real edit is still caught
	if err := installDemo(t, s, root, false, false); err == nil {
		t.Error("an edited reference file was overwritten")
	}
}

// The refusal names the file that holds the edits, not the SKILL.md.
func TestSkillFolder_keptNamesTheEditedFile(t *testing.T) {
	s, root := demoSkill(), t.TempDir()
	dir := filepath.Join(root, s.dirName)
	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatal(err)
	}
	writeFolderFile(t, dir, "references/a.md", "my own notes\n")
	err := installDemo(t, s, root, false, false)
	var ce *clierr.Error
	if !errors.As(err, &ce) || !strings.Contains(ce.Message, filepath.Join("references", "a.md")) {
		t.Errorf("the refusal should name references/a.md, got %v", err)
	}
}

// A file that is there and cannot be read may hold anything: it is kept like an
// edit, not replaced as if it were missing.
func TestSkillFolder_unreadableFileIsNotOverwritten(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("file modes do not stop this user from reading")
	}
	s, root := demoSkill(), t.TempDir()
	dir := filepath.Join(root, s.dirName)
	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatal(err)
	}
	ref := filepath.Join(dir, "references", "a.md")
	if err := os.Chmod(ref, 0o200); err != nil { // writable, so only the refusal can keep it
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ref, 0o644) })
	err := installDemo(t, s, root, false, false)
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.Code != clierr.CodeDestructiveRefused {
		t.Errorf("an unreadable reference file must be kept and refused, got %v", err)
	}
	if err := os.Chmod(ref, 0o644); err != nil {
		t.Fatal(err)
	}
	if !fileIs(t, ref, s.files["references/a.md"]) {
		t.Error("an unreadable reference file was overwritten")
	}
}

// Each file is judged against the versions of that file, not against whole
// versions: an edit to a file a later version added is kept, and so is a file of
// the user's own at a path a later version starts to ship.
func TestSkillFolder_editToAFileAddedLaterIsKept(t *testing.T) {
	for _, tc := range []struct {
		name string
		put  func(t *testing.T, dir string) string // lays out the copy, returns the edited file
	}{
		{"an edit to a file the next version added", func(t *testing.T, dir string) string {
			writeFolderFile(t, dir, "SKILL.md", "x\n")
			writeFolderFile(t, dir, "references/a.md", "alpha\n")
			writeFolderFile(t, dir, "references/deep/b.md", "beta of the next version\n")
			return writeFolderFile(t, dir, "references/deep/b.md", "my own beta\n")
		}},
		{"the user's own file at a path the skill starts to ship", func(t *testing.T, dir string) string {
			writeFolderFile(t, dir, "SKILL.md", "x\n")
			writeFolderFile(t, dir, "references/a.md", "alpha\n")
			return writeFolderFile(t, dir, "references/deep/b.md", "mine\n")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, root := demoSkill(), t.TempDir()
			dir := filepath.Join(root, s.dirName)
			shipFolderVersion(t, s.dirName, map[string]string{"SKILL.md": "x\n", "references/a.md": "alpha\n"})
			shipFolderVersion(t, s.dirName, map[string]string{"SKILL.md": "x\n", "references/a.md": "alpha\n", "references/deep/b.md": "beta of the next version\n"})
			edited := tc.put(t, dir)
			want, _ := os.ReadFile(edited)

			err := installDemo(t, s, root, false, false)
			var ce *clierr.Error
			if !errors.As(err, &ce) || ce.Code != clierr.CodeDestructiveRefused || !strings.Contains(ce.Message, filepath.Join("references", "deep", "b.md")) {
				t.Fatalf("want the edited file refused and named, got %v", err)
			}
			if got, _ := os.ReadFile(edited); string(got) != string(want) {
				t.Errorf("the edit was overwritten: %q", got)
			}
		})
	}
}

// A copy left half updated, some files of one release and some of another, holds
// no edit: the install finishes it.
func TestSkillFolder_halfUpdatedCopyIsNotAnEdit(t *testing.T) {
	s, root := demoSkill(), t.TempDir()
	dir := filepath.Join(root, s.dirName)
	shipFolderVersion(t, s.dirName, map[string]string{"SKILL.md": "x\n", "references/a.md": "alpha before\n"})
	writeFolderFile(t, dir, "SKILL.md", "x\n")                             // still the old release
	writeFolderFile(t, dir, "references/a.md", s.files["references/a.md"]) // already the new one
	if err := installDemo(t, s, root, false, false); err != nil {
		t.Fatalf("a half updated copy was refused: %v", err)
	}
	wantSkillFiles(t, dir, s)
}

func TestSkillFolder_pathsAndGuardCoverEveryFile(t *testing.T) {
	s := demoSkill()
	dir := filepath.Join(t.TempDir(), "repo", "skills", s.dirName)
	paths := skillPaths(s, dir)
	for _, want := range []string{dir, filepath.Join(dir, "SKILL.md"), filepath.Join(dir, "references", "deep", "b.md")} {
		if !slices.Contains(paths, want) {
			t.Errorf("skillPaths misses %s", want)
		}
	}

	repo, outside := t.TempDir(), t.TempDir()
	dir = filepath.Join(repo, ".claude", "skills", s.dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if p := firstOutside(repo, skillPaths(s, dir)); p != "" {
		t.Fatalf("a plain folder in the repository was refused at %s", p)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "references")); err != nil {
		t.Skipf("cannot make a symlink here: %v", err)
	}
	if firstOutside(repo, skillPaths(s, dir)) == "" {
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
	shipFolderVersion(t, s.dirName, map[string]string{"SKILL.md": "older\n"})

	if err := installDemo(t, s, root, false, false); err == nil {
		t.Fatal("the install worked although references cannot be made")
	}
	if !fileIs(t, md, "older\n") {
		t.Error("SKILL.md was replaced before the reference files were written")
	}
}
