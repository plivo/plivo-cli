package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/skills"
)

// skillMDOf is the bundled SKILL.md of one skill folder.
func skillMDOf(dir string) string { return skillBy(dir).skillMD() }

// skillBy finds a bundled skill by its folder name.
func skillBy(dir string) bundledSkill {
	i := slices.IndexFunc(bundledSkills, func(s bundledSkill) bool { return s.dirName == dir })
	if i < 0 {
		panic("no bundled skill " + dir)
	}
	return bundledSkills[i]
}

func TestResolveSkillDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows

	t.Run("default lands under ~/.claude/skills/plivo-cli", func(t *testing.T) {
		got, err := resolveSkillDir("", "plivo-cli")
		if err != nil {
			t.Fatalf("resolveSkillDir(\"\"): %v", err)
		}
		want := filepath.Join(home, ".claude", "skills", "plivo-cli")
		if got != want {
			t.Errorf("default dir = %q, want %q", got, want)
		}
	})

	t.Run("absolute override is returned as-is", func(t *testing.T) {
		override := filepath.Join(t.TempDir(), "agent", "plivo-cli")
		got, err := resolveSkillDir(override, "plivo-cli")
		if err != nil {
			t.Fatalf("resolveSkillDir(%q): %v", override, err)
		}
		if got != override {
			t.Errorf("override dir = %q, want %q", got, override)
		}
	})

	t.Run("tilde override expands to home", func(t *testing.T) {
		got, err := resolveSkillDir("~/agent/plivo-cli", "plivo-cli")
		if err != nil {
			t.Fatalf("resolveSkillDir(tilde): %v", err)
		}
		want := filepath.Join(home, "agent", "plivo-cli")
		if got != want {
			t.Errorf("tilde dir = %q, want %q", got, want)
		}
	})
}

// TestSkillInstall_writesFile drives runSkillInstall against a temp --dir and
// asserts the embedded skill lands at <dir>/SKILL.md byte-for-byte. No network.
func TestSkillInstall_writesFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "plivo-cli")

	skillDir = dir
	skillPrint = false
	dryRunFlag = false
	t.Cleanup(func() { skillDir = ""; skillPrint = false; dryRunFlag = false })

	if err := runSkillInstall(skillInstallCmd, nil); err != nil {
		t.Fatalf("runSkillInstall: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, skillFileName))
	if err != nil {
		t.Fatalf("read installed skill: %v", err)
	}
	if string(got) != skillMDOf("plivo-cli") {
		t.Errorf("installed skill differs from embedded SkillMD (%d vs %d bytes)", len(got), len(skillMDOf("plivo-cli")))
	}
}

// TestSkillInstall_dryRunWritesNothing ensures --dry-run reports but never
// touches disk.
func TestSkillInstall_dryRunWritesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plivo-cli")

	skillDir = dir
	skillPrint = false
	dryRunFlag = true
	t.Cleanup(func() { skillDir = ""; skillPrint = false; dryRunFlag = false })

	if err := runSkillInstall(skillInstallCmd, nil); err != nil {
		t.Fatalf("runSkillInstall (dry-run): %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, skillFileName)); !os.IsNotExist(err) {
		t.Errorf("dry-run wrote a file (stat err = %v), want it absent", err)
	}
}

// TestSkillInstall_printToStdout verifies --print emits the embedded skill and
// installs nothing.
func TestSkillInstall_printToStdout(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plivo-cli")

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w

	skillDir = dir
	skillPrint = true
	dryRunFlag = false
	t.Cleanup(func() { skillDir = ""; skillPrint = false; dryRunFlag = false })

	runErr := runSkillInstall(skillInstallCmd, nil)
	_ = w.Close()
	os.Stdout = orig
	if runErr != nil {
		t.Fatalf("runSkillInstall (--print): %v", runErr)
	}

	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != skillMDOf("plivo-cli") {
		t.Errorf("--print output differs from embedded SkillMD (%d vs %d bytes)", len(out), len(skillMDOf("plivo-cli")))
	}
	// --print must not install.
	if _, err := os.Stat(filepath.Join(dir, skillFileName)); !os.IsNotExist(err) {
		t.Errorf("--print wrote a file (stat err = %v), want it absent", err)
	}
}

// The CX agents skill is listed first, and bare `skill install` still writes
// the CLI skill.
func TestSkillInstall_agentsSkillIsListedFirst(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Cleanup(func() { skillDir = ""; skillPrint = false; dryRunFlag = false })

	if s, _ := lookupSkill(""); bundledSkills[0].selector != "agents" || s.selector != "cli" {
		t.Fatalf("first skill %q, default %q; want agents first and cli as the default", bundledSkills[0].selector, s.selector)
	}
	if err := runSkillInstall(nil, []string{"agents"}); err != nil {
		t.Fatalf("install agents: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(home, ".claude", "skills", "plivo-cx-agents", skillFileName)); err != nil || string(got) != skillMDOf("plivo-cx-agents") {
		t.Errorf("install agents didn't write the embedded skill (err %v)", err)
	}
}

// --dir names a single destination, so "all" would write both skills over each
// other. That must be an error, not a silent overwrite.
func TestSkillInstall_allRejectsDirAndPrint(t *testing.T) {
	t.Cleanup(func() { skillDir = ""; skillPrint = false; dryRunFlag = false })

	skillDir = t.TempDir()
	if err := runSkillInstall(nil, []string{"all"}); err == nil {
		t.Error("all + --dir must error rather than overwrite one skill with the other")
	}
	skillDir = ""

	skillPrint = true
	if err := runSkillInstall(nil, []string{"all"}); err == nil {
		t.Error("all + --print must error rather than concatenate two skills")
	}
}

func TestSkillInstall_unknownSelectorIsRejected(t *testing.T) {
	t.Cleanup(func() { skillDir = ""; skillPrint = false; dryRunFlag = false })
	err := runSkillInstall(nil, []string{"nope"})
	if err == nil {
		t.Fatal("unknown selector must error")
	}
	if !strings.Contains(err.Error(), "cli") {
		t.Errorf("error should list the available skills, got: %v", err)
	}
}

// Every bundled skill must install byte-identically to what is embedded. A
// broken //go:embed yields an empty string rather than a build failure, so
// this is the check that a skill actually shipped.
func TestSkillInstall_allBundledSkillsInstallByteIdentical(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Cleanup(func() { skillDir = ""; skillPrint = false; dryRunFlag = false })

	if err := runSkillInstall(nil, []string{"all"}); err != nil {
		t.Fatalf("install all: %v", err)
	}
	for _, sk := range bundledSkills {
		got, err := os.ReadFile(filepath.Join(home, ".claude", "skills", sk.dirName, skillFileName))
		if err != nil {
			t.Errorf("%s: not installed by `all`: %v", sk.selector, err)
			continue
		}
		if string(got) != sk.skillMD() {
			t.Errorf("%s: installed %d bytes, embedded %d — content differs", sk.selector, len(got), len(sk.skillMD()))
		}
		if !strings.HasPrefix(string(got), "---") {
			t.Errorf("%s: installed file lost its YAML frontmatter; agents parse that to discover the skill", sk.selector)
		}
	}
}

// v1.1.3 installed plivo-first-agent, whose flow now lives in
// plivo-audio-streaming. Two skills claiming the same request make an agent
// pick between them, so installing the replacement removes the old copy from
// the default skills root, and from nowhere else.
// Its SKILL.md is renamed SKILL.md.retired, not deleted: it may hold edits.
func TestSkillInstall_removesRetiredFirstAgentSkill(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Cleanup(func() { skillDir = ""; skillPrint = false; dryRunFlag = false })

	old := filepath.Join(writeRetiredSkill(t, filepath.Join(home, ".claude", "skills")), skillFileName)

	dryRunFlag = true
	if err := runSkillInstall(nil, []string{"audio-streaming"}); err != nil {
		t.Fatalf("dry-run install: %v", err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("--dry-run removed the retired skill: %v", err)
	}
	dryRunFlag = false

	// --dir names the skill's own folder: a sibling plivo-first-agent there, or
	// the copy in the default root, is not the install's to remove.
	other := t.TempDir()
	sibling := filepath.Join(writeRetiredSkill(t, other), skillFileName)
	skillDir = filepath.Join(other, "plivo-audio-streaming")
	if err := runSkillInstall(nil, []string{"audio-streaming"}); err != nil {
		t.Fatalf("--dir install: %v", err)
	}
	for _, p := range []string{sibling, old} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("--dir install removed %s: %v", p, err)
		}
	}
	skillDir = ""

	if err := runSkillInstall(nil, []string{"audio-streaming"}); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) || !fileIs(t, old+".retired", "---\nname: plivo-first-agent\n---\n") {
		t.Errorf("plivo-first-agent not renamed SKILL.md.retired after installing its replacement (stat err: %v)", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "plivo-audio-streaming", skillFileName)); err != nil {
		t.Errorf("replacement not installed: %v", err)
	}
}

// The retired folder may hold the user's own files. Only the SKILL.md that
// v1.1.3 wrote goes, and that is enough to stop agents loading the old skill.
func TestSkillInstall_keepsUserFilesInRetiredSkillFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Cleanup(func() { skillDir = ""; skillPrint = false; dryRunFlag = false })

	old := writeRetiredSkill(t, filepath.Join(home, ".claude", "skills"))
	notes := filepath.Join(old, "notes.md")
	if err := os.WriteFile(notes, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A copy retired before is the user's too, and os.Rename would replace it.
	earlier := filepath.Join(old, skillFileName+".retired")
	if err := os.WriteFile(earlier, []byte("retired before"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := runSkillInstall(nil, []string{"audio-streaming"}); err != nil {
		t.Fatalf("install failed because the retired folder held another file: %v", err)
	}
	if !fileIs(t, earlier, "retired before") || !fileIs(t, earlier+".2", "---\nname: plivo-first-agent\n---\n") {
		t.Error("want the copy retired before kept, and this one in SKILL.md.retired.2")
	}
	if _, err := os.Stat(filepath.Join(old, skillFileName)); !os.IsNotExist(err) {
		t.Errorf("retired SKILL.md still there, so agents keep loading the old skill (stat err: %v)", err)
	}
	if _, err := os.Stat(notes); err != nil {
		t.Errorf("the user's own file was deleted: %v", err)
	}
}

func writeRetiredSkill(t *testing.T, root string) string {
	t.Helper()
	old := filepath.Join(root, "plivo-first-agent")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, skillFileName), []byte("---\nname: plivo-first-agent\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return old
}

func TestSkillList_reportsEverySkillAndItsState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Cleanup(func() { skillDir = ""; skillPrint = false; dryRunFlag = false; outputFormat = "" })

	outputFormat = "json"
	var buf bytes.Buffer

	// Nothing installed yet.
	rows := skillListRows(t)
	if len(rows) != len(bundledSkills) {
		t.Fatalf("listed %d skills, want %d", len(rows), len(bundledSkills))
	}
	for _, r := range rows {
		if r.State != skillStateAbsent {
			t.Errorf("%s: state %q before any install, want %q", r.Selector, r.State, skillStateAbsent)
		}
	}

	// Install one, then it reports installed.
	if err := runSkillInstall(nil, []string{bundledSkills[0].selector}); err != nil {
		t.Fatalf("install: %v", err)
	}
	for _, r := range skillListRows(t) {
		if r.Selector == bundledSkills[0].selector && r.State != skillStateCurrent {
			t.Errorf("after installing %s, state = %q, want %q", r.Selector, r.State, skillStateCurrent)
		}
	}

	// Tamper with it: that is the drift embedding creates, and the state that
	// tells a user to re-run install.
	p := filepath.Join(home, ".claude", "skills", bundledSkills[0].dirName, skillFileName)
	if err := os.WriteFile(p, []byte("--- \nstale content from an older binary\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, r := range skillListRows(t) {
		if r.Selector == bundledSkills[0].selector {
			found = true
			if r.State != skillStateStale {
				t.Errorf("a modified skill reports %q, want %q", r.State, skillStateStale)
			}
		}
	}
	if !found {
		t.Error("the tampered skill vanished from the listing")
	}
	_ = buf
}

// skillListRows runs `skill list` in JSON mode and decodes the envelope.
func skillListRows(t *testing.T) []skillListEntry {
	t.Helper()
	prev := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	runErr := runSkillList(nil, nil)
	w.Close()
	os.Stdout = prev
	if runErr != nil {
		t.Fatalf("skill list: %v", runErr)
	}
	var env struct {
		Data []skillListEntry `json:"data"`
	}
	if err := json.NewDecoder(r).Decode(&env); err != nil {
		t.Fatalf("decode skill list envelope: %v", err)
	}
	return env.Data
}

// fakeRepo makes a temp git repository (a .git directory, or the .git file a
// linked worktree has) and runs the test from a folder nested inside it, with
// HOME on a separate temp dir. --project tests use it so an install can reach
// neither the real home nor this repository.
func fakeRepo(t *testing.T, gitFile bool) (root, home string) {
	t.Helper()
	root = t.TempDir()
	git := filepath.Join(root, ".git")
	var err error
	if gitFile {
		err = os.WriteFile(git, []byte("gitdir: /elsewhere/.git/worktrees/x\n"), 0o644)
	} else {
		err = os.Mkdir(git, 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "src", "app")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return root, home
}

func projectSkillPath(root, dirName string) string {
	return filepath.Join(root, ".claude", "skills", dirName, skillFileName)
}

func TestFindGitRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	// A linked worktree or submodule has a .git FILE, and is the nearer root.
	inner := filepath.Join(root, "a")
	if err := os.WriteFile(filepath.Join(inner, ".git"), []byte("gitdir: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ start, want string }{
		{root, root},
		{deep, inner},
		{inner, inner},
	} {
		if got, ok := findGitRoot(tc.start); !ok || got != tc.want {
			t.Errorf("findGitRoot(%s) = %q, %v; want %q", tc.start, got, ok, tc.want)
		}
	}

	outside := t.TempDir()
	if got, ok := findGitRoot(outside); ok {
		t.Skipf("the temp dir is inside a git repository (%s); can't test the outside case here", got)
	}
}

func TestSkillInstall_projectInstallsAtTheRepoRoot(t *testing.T) {
	for _, gitFile := range []bool{false, true} {
		root, home := fakeRepo(t, gitFile)

		if err, _, stderr := execCmd(t, "skill", "install", "all", "--project"); err != nil {
			t.Fatalf("install all --project (git file: %v): %v\n%s", gitFile, err, stderr)
		}
		for _, sk := range bundledSkills {
			got, err := os.ReadFile(projectSkillPath(root, sk.dirName))
			if err != nil {
				t.Errorf("%s not installed in the project: %v", sk.selector, err)
				continue
			}
			if string(got) != sk.skillMD() {
				t.Errorf("%s: project copy differs from the bundled skill", sk.selector)
			}
		}
		if _, err := os.Stat(filepath.Join(home, ".claude")); !os.IsNotExist(err) {
			t.Errorf("--project also wrote under HOME (stat err: %v)", err)
		}
	}
}

func TestSkillInstall_projectRefusesOutsideARepo(t *testing.T) {
	dir := t.TempDir()
	if got, ok := findGitRoot(dir); ok {
		t.Skipf("the temp dir is inside a git repository (%s)", got)
	}
	t.Chdir(dir)
	t.Setenv("HOME", t.TempDir())

	for _, verb := range []string{"install", "list"} {
		err, _, _ := execCmd(t, "skill", verb, "--project")
		var ce *clierr.Error
		if !errors.As(err, &ce) || ce.Code != clierr.CodeBadInput {
			t.Fatalf("%s: err = %v, want BAD_INPUT", verb, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude")); !os.IsNotExist(err) {
		t.Errorf("wrote into a folder that is not a repository (stat err: %v)", err)
	}
}

func TestSkillList_projectShowsTheRepositorysSkills(t *testing.T) {
	root, _ := fakeRepo(t, false)
	if err, _, stderr := execCmd(t, "skill", "install", "voice-xml", "--project"); err != nil {
		t.Fatalf("install --project: %v\n%s", err, stderr)
	}
	outputFormat, skillProject = "json", true
	t.Cleanup(func() { outputFormat, skillProject = "", false })
	for _, r := range skillListRows(t) {
		want := skillStateAbsent
		if r.Selector == "voice-xml" {
			want = skillStateCurrent
		}
		if r.State != want || r.Path != projectSkillPath(root, r.InstallsTo) {
			t.Errorf("%+v, want %q at the project path", r, want)
		}
	}
}

func TestSkillInstall_agentCodexInstallsIntoAgentsSkills(t *testing.T) {
	_, home := fakeRepo(t, false)
	if err, _, stderr := execCmd(t, "skill", "install", "all", "--agent", "codex"); err != nil {
		t.Fatalf("install all --agent codex: %v\n%s", err, stderr)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); !skillsCurrentIn(filepath.Join(home, ".agents", "skills")) || !os.IsNotExist(err) {
		t.Errorf("want every skill in ~/.agents/skills and none in ~/.claude (stat err: %v)", err)
	}
	for _, args := range [][]string{
		{"skill", "install", "--agent", "codex", "--project"},
		{"skill", "install", "--agent", "codex", "--dir", t.TempDir()},
		{"skill", "install", "--agent", "cursor"},
	} {
		err, _, _ := execCmd(t, args...)
		var ce *clierr.Error
		if !errors.As(err, &ce) || ce.Code != clierr.CodeBadFlag {
			t.Errorf("%v: err = %v, want BAD_FLAG", args, err)
		}
	}
}

// list --agent shows the folder that agent reads, as install --agent fills
// it; without --agent it is still ~/.claude/skills.
func TestSkillList_agentShowsThatAgentsFolder(t *testing.T) {
	_, home := fakeRepo(t, false)
	if err, _, stderr := execCmd(t, "skill", "install", "all", "--agent", "codex"); err != nil {
		t.Fatalf("install all --agent codex: %v\n%s", err, stderr)
	}
	outputFormat = "json"
	t.Cleanup(func() { outputFormat, skillAgent = "", "" })
	for agent, dir := range map[string]string{"": ".claude", "codex": ".agents"} {
		skillAgent = agent
		for _, r := range skillListRows(t) {
			want := filepath.Join(home, dir, "skills", r.InstallsTo, skillFileName)
			if r.Path != want || (r.State == skillStateCurrent) != (agent == "codex") {
				t.Errorf("--agent %q: %+v, want %s, installed only in ~/.agents/skills", agent, r, want)
			}
		}
	}
	// The flag itself, refused with --project as install refuses it.
	if err, _, _ := execCmd(t, "skill", "list", "--agent", "codex", "--project"); err == nil || !strings.Contains(err.Error(), "combined with --project,") {
		t.Errorf("--agent with --project: %v, want it refused, naming --project alone", err)
	}
}

func TestSkillInstall_projectAndDirConflict(t *testing.T) {
	root, _ := fakeRepo(t, false)
	other := filepath.Join(t.TempDir(), "plivo-cli")

	err, _, _ := execCmd(t, "skill", "install", "--project", "--dir", other)
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.Code != clierr.CodeBadFlag {
		t.Fatalf("err = %v, want BAD_FLAG", err)
	}
	for _, p := range []string{other, filepath.Join(root, ".claude")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("a rejected command wrote %s (stat err: %v)", p, err)
		}
	}
}

// A project copy is committed and shared, so it may hold the team's edits: one
// that differs is kept unless --force, while the rest of `all` still installs.
func TestSkillInstall_projectKeepsAFileThatDiffers(t *testing.T) {
	root, _ := fakeRepo(t, false)
	edited := projectSkillPath(root, "plivo-cli")
	if err := os.MkdirAll(filepath.Dir(edited), 0o755); err != nil {
		t.Fatal(err)
	}
	const mine = "---\nname: plivo-cli\n---\nour team's notes\n"
	if err := os.WriteFile(edited, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"skill", "install", "--project"},
		{"skill", "install", "--project", "--dry-run"},
		{"skill", "install", "all", "--project"},
	} {
		err, _, _ := execCmd(t, args...)
		var ce *clierr.Error
		if !errors.As(err, &ce) || ce.Code != clierr.CodeDestructiveRefused {
			t.Fatalf("%v: err = %v, want DESTRUCTIVE_REFUSED", args, err)
		}
		if !strings.Contains(ce.Message, edited) || !strings.Contains(ce.Hint, "--force") {
			t.Errorf("%v: want the kept file named and --force in the hint: %+v", args, ce)
		}
		if got, _ := os.ReadFile(edited); string(got) != mine {
			t.Fatalf("%v overwrote the project's edited skill", args)
		}
	}
	// `all` went on to install the skills that were not there yet.
	if _, err := os.Stat(projectSkillPath(root, "plivo-voice-xml")); err != nil {
		t.Errorf("`all` stopped at the kept file: %v", err)
	}

	if err, _, stderr := execCmd(t, "skill", "install", "--project", "--force"); err != nil {
		t.Fatalf("--force: %v\n%s", err, stderr)
	}
	if got, _ := os.ReadFile(edited); string(got) != skillMDOf("plivo-cli") {
		t.Error("--force did not overwrite the project copy")
	}
	// Same bytes again: nothing to refuse.
	if err, _, _ := execCmd(t, "skill", "install", "--project"); err != nil {
		t.Errorf("reinstalling an identical copy: %v", err)
	}
}

func TestSkillInstall_projectDryRunWritesNothing(t *testing.T) {
	root, _ := fakeRepo(t, false)
	if err, _, _ := execCmd(t, "skill", "install", "all", "--project", "--dry-run"); err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude")); !os.IsNotExist(err) {
		t.Errorf("--dry-run wrote into the project (stat err: %v)", err)
	}
}

// A clone brings its links along: --project refuses a linked skill folder or
// SKILL.md, even a dangling one, and a .claude that leads out of the
// repository, so nothing is written outside it.
func TestSkillInstall_projectRefusesToWriteThroughALink(t *testing.T) {
	for _, link := range []string{".claude", ".claude/skills/plivo-cli", ".claude/skills/plivo-cli/SKILL.md"} {
		root, _ := fakeRepo(t, false)
		outside := t.TempDir()
		target, p := outside, filepath.Join(root, filepath.FromSlash(link))
		if strings.HasSuffix(link, skillFileName) {
			target = filepath.Join(outside, skillFileName) // dangling: the install would create it
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, p); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		err, _, _ := execCmd(t, "skill", "install", "--project")
		var ce *clierr.Error
		if entries, _ := os.ReadDir(outside); !errors.As(err, &ce) || ce.Code != clierr.CodeBadInput || len(entries) > 0 {
			t.Errorf("%s: err = %v, wrote %d entries outside; want BAD_INPUT and none", link, err, len(entries))
		}
	}
}

// npx skills links .claude/skills/<skill> to its copy in .agents/skills: a link
// that stays in the repository is installed through.
func TestSkillInstall_projectInstallsThroughALinkInTheRepo(t *testing.T) {
	root, _ := fakeRepo(t, false)
	copyDir := filepath.Join(root, ".agents", "skills", "plivo-cli")
	link := filepath.Join(root, ".claude", "skills", "plivo-cli")
	for _, d := range []string{copyDir, filepath.Dir(link)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join("..", "..", ".agents", "skills", "plivo-cli"), link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err, _, _ := execCmd(t, "skill", "install", "--project"); err != nil || !fileIs(t, filepath.Join(copyDir, skillFileName), skillMDOf("plivo-cli")) {
		t.Errorf("install through an in-repo link: %v", err)
	}
}

// Git for Windows checks a committed skill out with CRLF line endings by
// default. That copy is the same skill, not an edit to keep.
func TestSkillInstall_projectReadsCRLFAsLF(t *testing.T) {
	root, _ := fakeRepo(t, false)
	p := projectSkillPath(root, "plivo-cli")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	crlf := func(s string) []byte { return []byte(strings.ReplaceAll(s, "\n", "\r\n")) }

	if err := os.WriteFile(p, crlf(skillMDOf("plivo-cli")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err, _, stderr := execCmd(t, "skill", "install", "--project"); err != nil {
		t.Fatalf("a CRLF checkout of the bundled skill was kept as an edit: %v\n%s", err, stderr)
	}

	edited := crlf(skillMDOf("plivo-cli") + "our team's notes\n")
	if err := os.WriteFile(p, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	err, _, _ := execCmd(t, "skill", "install", "--project")
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.Code != clierr.CodeDestructiveRefused {
		t.Fatalf("a CRLF copy with an edit: err = %v, want DESTRUCTIVE_REFUSED", err)
	}
	if got, _ := os.ReadFile(p); string(got) != string(edited) {
		t.Error("the edited CRLF copy was overwritten")
	}
}

// A home copy can hold edits too: one that matches no released version is
// kept, as `skill update` keeps it, unless --force.
func TestSkillInstall_homeKeepsAnEditedCopyUnlessForced(t *testing.T) {
	_, home := fakeRepo(t, false)
	p := writeSkillFile(t, home, "plivo-cli", "my own notes\n")
	err, _, _ := execCmd(t, "skill", "install")
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.Code != clierr.CodeDestructiveRefused || !fileIs(t, p, "my own notes\n") {
		t.Fatalf("err = %v, want DESTRUCTIVE_REFUSED and the edited copy kept", err)
	}
	if err, _, _ := execCmd(t, "skill", "install", "--force"); err != nil || !fileIs(t, p, skillMDOf("plivo-cli")) {
		t.Errorf("--force did not replace the edited copy: %v", err)
	}
}

// A home copy that a release shipped holds no edits, so it is still
// overwritten, as every earlier release did.
func TestSkillInstall_homeInstallStillOverwrites(t *testing.T) {
	_, home := fakeRepo(t, false)
	shipVersion(t, "plivo-cli", "older\n")
	p := filepath.Join(home, ".claude", "skills", "plivo-cli", skillFileName)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("older\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err, _, _ := execCmd(t, "skill", "install"); err != nil {
		t.Fatalf("home install: %v", err)
	}
	if got, _ := os.ReadFile(p); string(got) != skillMDOf("plivo-cli") {
		t.Error("a home install no longer overwrites")
	}
}

// The hash list is what tells a released copy from a user's edit, so the
// version this binary bundles must be on it: otherwise `skill update` would
// call its own output an edit.
func TestSkillHashes_listEveryBundledSkill(t *testing.T) {
	for _, s := range bundledSkills {
		for p, content := range s.files {
			if !slices.Contains(shippedDigests(s, p), skills.Digest([]byte(content))) {
				t.Errorf("%s: the bundled %s is not in cmd/skill_hashes.go; run `make skill-hashes`", s.selector, p)
			}
		}
	}
	for dir := range shippedSkillHashes {
		if !slices.ContainsFunc(bundledSkills, func(s bundledSkill) bool { return s.dirName == dir }) {
			t.Errorf("cmd/skill_hashes.go lists %q, which is not a bundled skill", dir)
		}
	}
	for dir := range shippedFileDigests {
		if !slices.ContainsFunc(bundledSkills, func(s bundledSkill) bool { return s.dirName == dir && s.isFolder() }) {
			t.Errorf("cmd/skill_hashes.go lists the files of %q, which is not a bundled folder skill", dir)
		}
	}
}

// skillUpdateHome points HOME at a temp dir and runs the test from a temp
// folder outside any repository, so `skill update` sees only that home.
func skillUpdateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	wd := t.TempDir()
	if got, ok := findGitRoot(wd); ok {
		t.Skipf("the temp dir is inside a git repository (%s)", got)
	}
	t.Chdir(wd)
	return home
}

// shipVersion makes content count as a released version of the single-file
// skill that installs into dir, for the length of the test.
func shipVersion(t *testing.T, dir, content string) {
	t.Helper()
	shipFolderVersion(t, dir, map[string]string{skillFileName: content})
}

func writeSkillFile(t *testing.T, root, dir, content string) string {
	t.Helper()
	return writeSkillIn(t, filepath.Join(root, ".claude", "skills"), dir, content)
}

// writeSkillIn writes the SKILL.md of the skill in dir under the skills folder.
func writeSkillIn(t *testing.T, skills, dir, content string) string {
	t.Helper()
	return writeFolderFile(t, filepath.Join(skills, dir), skillFileName, content)
}

func skillUpdateRows(t *testing.T, args ...string) []skillUpdateRow {
	t.Helper()
	err, stdout, stderr := execCmd(t, append([]string{"skill", "update", "-o", "json"}, args...)...)
	if err != nil {
		t.Fatalf("skill update %v: %v\n%s", args, err, stderr)
	}
	var env struct {
		Data []skillUpdateRow `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil || env.Data == nil {
		t.Fatalf("decode %q: %v (data must be a list, even an empty one)", stdout, err)
	}
	return env.Data
}

func fileIs(t *testing.T, path, want string) bool {
	t.Helper()
	got, err := os.ReadFile(path)
	return err == nil && string(got) == want
}

const olderCLISkill = "---\nname: plivo-cli\n---\nan older release\n"

func TestSkillUpdate_replacesAReleasedVersion(t *testing.T) {
	home := skillUpdateHome(t)
	shipVersion(t, "plivo-cli", olderCLISkill)
	p := writeSkillFile(t, home, "plivo-cli", olderCLISkill)
	newLines := strings.Count(skillMDOf("plivo-cli"), "\n")

	err, stdout, _ := execCmd(t, "skill", "update", "-o", "table")
	if err != nil {
		t.Fatalf("skill update: %v", err)
	}
	if want := fmt.Sprintf("4 -> %d lines", newLines); !strings.Contains(stdout, want) || !strings.Contains(stdout, p) {
		t.Errorf("want %q and the path in the table, got:\n%s", want, stdout)
	}
	if !fileIs(t, p, skillMDOf("plivo-cli")) {
		t.Fatal("the released copy was not replaced")
	}

	rows := skillUpdateRows(t)
	if len(rows) != 1 || rows[0].Result != "up_to_date" || rows[0].OldLines != newLines {
		t.Errorf("second run: %+v, want one up_to_date row", rows)
	}
}

func TestSkillUpdate_keepsAnEditedCopyUnlessForced(t *testing.T) {
	home := skillUpdateHome(t)
	const mine = "---\nname: plivo-cli\n---\nmy own notes\n"
	p := writeSkillFile(t, home, "plivo-cli", mine)

	err, _, stderr := execCmd(t, "skill", "update", "-o", "table")
	if err != nil {
		t.Fatalf("skill update: %v", err)
	}
	if !strings.Contains(stderr, "--force") {
		t.Errorf("want --force named on stderr, got:\n%s", stderr)
	}
	if rows := skillUpdateRows(t); len(rows) != 1 || rows[0].Result != "kept" {
		t.Errorf("rows = %+v, want one kept row", rows)
	}
	if !fileIs(t, p, mine) {
		t.Fatal("an edited copy was overwritten without --force")
	}

	if rows := skillUpdateRows(t, "--force"); len(rows) != 1 || rows[0].Result != "updated" {
		t.Errorf("--force rows = %+v", rows)
	}
	if !fileIs(t, p, skillMDOf("plivo-cli")) {
		t.Error("--force did not replace the edited copy")
	}
}

func TestSkillUpdate_dryRunWritesNothing(t *testing.T) {
	home := skillUpdateHome(t)
	shipVersion(t, "plivo-cli", olderCLISkill)
	p := writeSkillFile(t, home, "plivo-cli", olderCLISkill)

	rows := skillUpdateRows(t, "--dry-run")
	if len(rows) != 1 || rows[0].Result != "would_update" || rows[0].OldLines != 4 {
		t.Errorf("rows = %+v, want one would_update row", rows)
	}
	if !fileIs(t, p, olderCLISkill) {
		t.Error("--dry-run wrote the file")
	}
}

// Every agent's skills folder is updated, at home and in the repository, and
// an edited copy in any of them is kept.
func TestSkillUpdate_coversEveryAgentsFolderAtHomeAndInTheRepo(t *testing.T) {
	root, home := fakeRepo(t, false)
	const older = "---\nname: plivo-voice-xml\n---\nolder\n"
	shipVersion(t, "plivo-voice-xml", older)
	var paths []string
	for _, base := range []string{home, root} {
		for _, dir := range agentSkillsDirs {
			paths = append(paths, writeSkillIn(t, filepath.Join(base, dir), "plivo-voice-xml", older))
		}
	}
	edited := writeSkillIn(t, filepath.Join(home, ".agents", "skills"), "plivo-cli", "my own notes\n")

	if rows := skillUpdateRows(t); len(rows) != len(paths)+1 {
		t.Fatalf("rows = %+v, want a copy in each agent's folder at home and in the project, and the kept one", rows)
	}
	for _, p := range paths {
		if !fileIs(t, p, skillMDOf("plivo-voice-xml")) {
			t.Errorf("%s was not updated", p)
		}
	}
	if !fileIs(t, edited, "my own notes\n") {
		t.Error("an edited copy in ~/.agents/skills was overwritten without --force")
	}
}

// npx skills links ~/.claude/skills/<skill> to the copy in ~/.agents/skills:
// that copy is one row, updated once.
func TestSkillUpdate_aLinkedCopyIsOneRow(t *testing.T) {
	home := skillUpdateHome(t)
	shipVersion(t, "plivo-cli", olderCLISkill)
	copyDir := filepath.Dir(writeSkillIn(t, filepath.Join(home, ".agents", "skills"), "plivo-cli", olderCLISkill))
	link := filepath.Join(home, ".claude", "skills", "plivo-cli")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(copyDir, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if rows := skillUpdateRows(t); len(rows) != 1 || rows[0].Result != "updated" {
		t.Errorf("rows = %+v, want one updated row", rows)
	}
}

// In a repository, a copy reached through a link that leads out of it is
// refused, even with --force, and the other copies are still updated: a clone
// brings its links along.
func TestSkillUpdate_refusesALinkOutOfTheRepo(t *testing.T) {
	root, home := fakeRepo(t, false)
	shipVersion(t, "plivo-cli", olderCLISkill)
	homeCopy := writeSkillIn(t, filepath.Join(home, ".claude", "skills"), "plivo-cli", olderCLISkill)
	target := writeSkillIn(t, t.TempDir(), "plivo-cli", "not a skill\n")
	link := filepath.Join(root, ".claude", "skills", "plivo-cli")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(target), link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	for _, args := range [][]string{{"--force", "--dry-run"}, {"--force"}} {
		if rows := skillUpdateRows(t, args...); len(rows) != 2 || rows[1].Result != "refused" {
			t.Errorf("%v: rows = %+v, want the copy through the link refused", args, rows)
		}
	}
	if !fileIs(t, target, "not a skill\n") || !fileIs(t, homeCopy, skillMDOf("plivo-cli")) {
		t.Error("want the file the link leads to untouched, and the home copy updated")
	}
}

// update refreshes what is installed; it never installs.
func TestSkillUpdate_installsNothing(t *testing.T) {
	home := skillUpdateHome(t)
	if rows := skillUpdateRows(t); len(rows) != 0 {
		t.Errorf("rows = %+v, want none", rows)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); !os.IsNotExist(err) {
		t.Errorf("update created skills (stat err: %v)", err)
	}
}

// A Windows checkout with autocrlf turns a committed skill's LF into CRLF:
// that is the same version, not an edit.
func TestSkillUpdate_readsCRLFAsLF(t *testing.T) {
	home := skillUpdateHome(t)
	crlf := strings.ReplaceAll(skillMDOf("plivo-voice-xml"), "\n", "\r\n")
	p := writeSkillFile(t, home, "plivo-voice-xml", crlf)
	if rows := skillUpdateRows(t); len(rows) != 1 || rows[0].Result != "up_to_date" {
		t.Errorf("a CRLF copy of the bundled skill: %+v, want up_to_date", rows)
	}
	if !fileIs(t, p, crlf) {
		t.Error("an up-to-date copy was rewritten")
	}

	shipVersion(t, "plivo-cli", olderCLISkill)
	writeSkillFile(t, home, "plivo-cli", strings.ReplaceAll(olderCLISkill, "\n", "\r\n"))
	for _, r := range skillUpdateRows(t) {
		if r.Selector == "cli" && r.Result != "updated" {
			t.Errorf("a CRLF copy of a released version: %+v, want updated", r)
		}
	}
}

// v1.1.x installed plivo-first-agent, which plivo-audio-streaming replaced.
// update reports a copy still there with the command that cleans it up, and
// deletes nothing itself.
func TestSkillUpdate_reportsARetiredSkill(t *testing.T) {
	home := skillUpdateHome(t)
	old := filepath.Join(writeRetiredSkill(t, filepath.Join(home, ".claude", "skills")), skillFileName)

	var retired *skillUpdateRow
	rows := skillUpdateRows(t)
	for i := range rows {
		if rows[i].Result == "retired" {
			retired = &rows[i]
		}
	}
	if retired == nil || retired.Path != old || retired.Selector != "audio-streaming" ||
		retired.Hint != "plivo skill install audio-streaming" {
		t.Fatalf("rows = %+v, want a retired row for %s naming `plivo skill install audio-streaming`", rows, old)
	}
	err, stdout, _ := execCmd(t, "skill", "update", "-o", "table")
	if err != nil || !strings.Contains(stdout, "retired: run plivo skill install audio-streaming") {
		t.Errorf("the table does not name the fix (err %v):\n%s", err, stdout)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("update deleted the retired copy: %v", err)
	}

	// The command it names does clean it up.
	if err, _, _ := execCmd(t, "skill", "install", "audio-streaming"); err != nil {
		t.Fatalf("install audio-streaming: %v", err)
	}
	for _, r := range skillUpdateRows(t) {
		if r.Result == "retired" {
			t.Errorf("still reported after the fix: %+v", r)
		}
	}
}

// A project copy is not the CLI's to remove (no release wrote one there), so
// the fix it names is the project install plus deleting the old folder.
func TestSkillUpdate_reportsARetiredSkillInTheProject(t *testing.T) {
	root, _ := fakeRepo(t, false)
	old := writeRetiredSkill(t, filepath.Join(root, ".claude", "skills"))

	rows := skillUpdateRows(t)
	if len(rows) != 1 || rows[0].Result != "retired" ||
		rows[0].Hint != "plivo skill install audio-streaming --project, then delete "+old {
		t.Fatalf("rows = %+v", rows)
	}
	if _, err := os.Stat(filepath.Join(old, skillFileName)); err != nil {
		t.Errorf("update deleted the retired project copy: %v", err)
	}
}

// Skills kept out of plugin/skills: they pip-install packages, clone an example
// and download a tunnel tool, which the Claude directory policy does not allow in
// a plugin. The Makefile's PLUGIN_EXCLUDE holds the same list.
var pluginExcluded = map[string]bool{"plivo-voice-agent": true, "plivo-audio-streaming": true}

// The folders `make plugin-skills` writes must hold every shipped file as it is,
// and nothing else: a file left over from an older version of a skill would
// ship in the plugins. plugin/skills holds every skill but the excluded ones.
func TestPluginSkillsMatchBundled(t *testing.T) {
	pluginRoot := filepath.Join("..", "plugin", "skills")
	copies := []string{
		filepath.Join("..", "skills"),
		pluginRoot,
		filepath.Join("..", "antigravity", "plivo", "skills"),
	}
	for _, root := range copies {
		want := 0
		for _, s := range bundledSkills {
			dir := filepath.Join(root, s.dirName)
			if root == pluginRoot && pluginExcluded[s.dirName] {
				if _, err := os.Stat(dir); err == nil {
					t.Errorf("%s ships in the plugin, which the directory policy does not allow: run `make plugin-skills`", dir)
				}
				continue
			}
			want++
			onDisk := map[string]bool{}
			err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, err := filepath.Rel(dir, path)
				onDisk[filepath.ToSlash(rel)] = true
				return err
			})
			if err != nil {
				t.Errorf("%s: %v: run `make plugin-skills`", dir, err)
				continue
			}
			for rel, want := range s.files {
				if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); err != nil || string(got) != want {
					t.Errorf("%s/%s is not the bundled file: run `make plugin-skills`", dir, rel)
				}
			}
			for rel := range onDisk {
				if _, ok := s.files[rel]; !ok {
					t.Errorf("%s/%s is not a bundled file: run `make plugin-skills`", dir, rel)
				}
			}
		}
		if entries, _ := os.ReadDir(root); root != copies[0] && len(entries) != want {
			t.Errorf("%s has %d skills, want %d", root, len(entries), want)
		}
	}
}
