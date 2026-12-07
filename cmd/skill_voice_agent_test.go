package cmd

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/plivo/plivo-cli/skills"
)

// voiceAgent is the folder skill the selector `voice-agent` installs.
func voiceAgent(t *testing.T) bundledSkill {
	t.Helper()
	s, err := lookupSkill("voice-agent")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.files) < 2 {
		t.Fatalf("plivo-voice-agent ships %d file(s); it is a folder skill", len(s.files))
	}
	return s
}

// wantSkillFiles fails for every file of s that is not in dir as shipped.
func wantSkillFiles(t *testing.T, dir string, s bundledSkill) {
	t.Helper()
	for rel, want := range s.files {
		if !fileIs(t, filepath.Join(dir, filepath.FromSlash(rel)), want) {
			t.Errorf("%s: %s is missing or differs from the bundled file", dir, rel)
		}
	}
}

// shipFolderVersion makes files count as a released version of the folder skill
// that installs into dir, for the length of the test.
func shipFolderVersion(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	prev, had := shippedSkillHashes[dir]
	prevSets, hadSets := shippedSkillFileSets[dir]
	shippedSkillHashes[dir] = append(slices.Clone(prev), skills.FolderDigest(files))
	shippedSkillFileSets[dir] = append(slices.Clone(prevSets), slices.Sorted(maps.Keys(files)))
	t.Cleanup(func() {
		if had {
			shippedSkillHashes[dir] = prev
		} else {
			delete(shippedSkillHashes, dir)
		}
		if hadSets {
			shippedSkillFileSets[dir] = prevSets
		} else {
			delete(shippedSkillFileSets, dir)
		}
	})
}

// The folder installs whole at all three places an agent reads skills. Every
// reference file the SKILL.md names ships (skills.TestSkillReferencesExist), so
// every shipped file being there is every file it names being there.
func TestVoiceAgentSkill_installsEveryFileEverywhere(t *testing.T) {
	s := voiceAgent(t)
	repo, home := fakeRepo(t, false)
	for _, c := range []struct {
		where string
		args  []string
		dir   string
	}{
		{"home", []string{"skill", "install", "voice-agent"}, filepath.Join(home, ".claude", "skills", s.dirName)},
		{"--project", []string{"skill", "install", "voice-agent", "--project"}, filepath.Join(repo, ".claude", "skills", s.dirName)},
		{"--agent codex", []string{"skill", "install", "voice-agent", "--agent", "codex"}, filepath.Join(home, ".agents", "skills", s.dirName)},
	} {
		if err, _, stderr := execCmd(t, c.args...); err != nil {
			t.Fatalf("%s: %v\n%s", c.where, err, stderr)
		}
		wantSkillFiles(t, c.dir, s)
	}
}

func TestVoiceAgentSkill_isInAll(t *testing.T) {
	s := voiceAgent(t)
	_, home := fakeRepo(t, false)
	if err, _, stderr := execCmd(t, "skill", "install", "all"); err != nil {
		t.Fatalf("install all: %v\n%s", err, stderr)
	}
	wantSkillFiles(t, filepath.Join(home, ".claude", "skills", s.dirName), s)
}

func TestVoiceAgentSkill_printLabelsEveryFile(t *testing.T) {
	s := voiceAgent(t)
	fakeRepo(t, false)
	err, stdout, stderr := execCmd(t, "skill", "install", "voice-agent", "--print")
	if err != nil {
		t.Fatalf("--print: %v\n%s", err, stderr)
	}
	for rel := range s.files {
		if !strings.Contains(stdout, "=== "+s.dirName+"/"+rel+" ===\n") {
			t.Errorf("--print has no header for %s", rel)
		}
	}
}

// list and update look at every file: an edit to one reference file makes the
// copy differ and keeps it, --force replaces the shipped files and not the
// user's own.
func TestVoiceAgentSkill_listAndUpdateSeeEveryFile(t *testing.T) {
	s := voiceAgent(t)
	_, home := fakeRepo(t, false)
	dir := filepath.Join(home, ".claude", "skills", s.dirName)
	if err, _, stderr := execCmd(t, "skill", "install", "voice-agent"); err != nil {
		t.Fatalf("install: %v\n%s", err, stderr)
	}
	state := func() string {
		for _, r := range skillListRows(t) {
			if r.Selector == "voice-agent" {
				return r.State
			}
		}
		t.Fatal("voice-agent is not listed")
		return ""
	}
	if got := state(); got != skillStateCurrent {
		t.Fatalf("state after install = %q", got)
	}

	ref := filepath.Join(dir, "references", "sip.md")
	mine := writeFolderFile(t, dir, "my-notes.md", "mine\n")
	if err := os.WriteFile(ref, []byte("our team's SIP notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != skillStateStale {
		t.Errorf("state with an edited reference file = %q, want %q", got, skillStateStale)
	}
	if rows := skillUpdateRows(t); len(rows) != 1 || rows[0].Result != "kept" {
		t.Errorf("update of an edited folder = %+v, want one kept row", rows)
	}
	if rows := skillUpdateRows(t, "--force"); len(rows) != 1 || rows[0].Result != "updated" {
		t.Errorf("update --force = %+v, want one updated row", rows)
	}
	wantSkillFiles(t, dir, s)
	if !fileIs(t, mine, "mine\n") {
		t.Error("--force removed a file the user added")
	}
}

// olderVoiceAgent is a version of the skill an older release could have shipped.
var olderVoiceAgent = map[string]string{"SKILL.md": "---\nname: plivo-voice-agent\n---\nolder\n", "references/setup.md": "older setup\n"}

func TestVoiceAgentSkill_updateReplacesAReleasedVersion(t *testing.T) {
	s := voiceAgent(t)
	home := skillUpdateHome(t)
	dir := filepath.Join(home, ".claude", "skills", s.dirName)
	older := olderVoiceAgent
	for rel, c := range older {
		writeFolderFile(t, dir, rel, c)
	}
	if rows := skillUpdateRows(t); len(rows) != 1 || rows[0].Result != "kept" {
		t.Fatalf("an unreleased older copy = %+v, want kept", rows)
	}
	shipFolderVersion(t, s.dirName, older)
	if rows := skillUpdateRows(t); len(rows) != 1 || rows[0].Result != "updated" {
		t.Fatalf("a released older copy = %+v, want updated", rows)
	}
	wantSkillFiles(t, dir, s)
}

// A clone brings its links along, so update must refuse to write a reference
// file through one that leads out of the repository, not only SKILL.md.
func TestVoiceAgentSkill_updateRefusesAReferenceLinkOutOfTheRepo(t *testing.T) {
	s := voiceAgent(t)
	root, _ := fakeRepo(t, false)
	dir := filepath.Join(root, ".claude", "skills", s.dirName)
	outside := t.TempDir()
	older := olderVoiceAgent
	writeFolderFile(t, dir, "SKILL.md", older["SKILL.md"])
	writeFolderFile(t, outside, "setup.md", older["references/setup.md"])
	if err := os.Symlink(outside, filepath.Join(dir, "references")); err != nil {
		t.Skipf("cannot make a symlink here: %v", err)
	}
	shipFolderVersion(t, s.dirName, older)

	rows := skillUpdateRows(t)
	if len(rows) != 1 || rows[0].Result != "refused" {
		t.Fatalf("update through a reference link = %+v, want one refused row", rows)
	}
	if !fileIs(t, filepath.Join(outside, "setup.md"), older["references/setup.md"]) {
		t.Error("update wrote through the link")
	}
}
