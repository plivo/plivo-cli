package cmd

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func readSkillsSh(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "skills.sh"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// skills.sh cannot read the embedded files, so it carries its own list of what
// a skill with reference files ships, and which folder each selector fetches.
// Both must follow skills/, or the one-line installer ships half a skill.
func TestSkillsShFileLists(t *testing.T) {
	sh := readSkillsSh(t)
	listed := map[string][]string{}
	for _, m := range regexp.MustCompile(`(plivo-[a-z-]+)\)\s*echo "([^"]*)"`).FindAllStringSubmatch(sh, -1) {
		listed[m[1]] = strings.Fields(m[2])
	}
	for _, s := range bundledSkills {
		want := slices.Sorted(maps.Keys(s.files))
		got, ok := listed[s.dirName]
		switch {
		case len(want) == 1 && ok:
			t.Errorf("skills.sh lists files for %s, which ships only a SKILL.md", s.dirName)
		case len(want) > 1 && !slices.Equal(slices.Sorted(slices.Values(got)), want):
			t.Errorf("skills.sh files for %s = %v, want %v", s.dirName, got, want)
		}
		entry := s.selector + ":skills/" + s.dirName + ":" + s.dirName
		if !strings.Contains(sh, `"`+entry+`"`) {
			t.Errorf("skills.sh has no %q entry for the %s selector", entry, s.selector)
		}
		if !strings.Contains(sh, s.selector+")") {
			t.Errorf("skills.sh does not accept the %s selector", s.selector)
		}
	}
	for dir := range listed {
		if !slices.ContainsFunc(bundledSkills, func(s bundledSkill) bool { return s.dirName == dir }) {
			t.Errorf("skills.sh lists files for %s, which is not a bundled skill", dir)
		}
	}
}

// Run the script as a user would, against the files of this repository instead
// of GitHub, and check the whole folder lands and a user's own file survives.
func TestSkillsSh_installsTheWholeFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skills.sh is POSIX sh")
	}
	for _, tool := range []string{"sh", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s on this machine", tool)
		}
	}
	repo, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("curl", "-fsS", "-o", os.DevNull, "file://"+filepath.ToSlash(filepath.Join(repo, "skills.sh"))).Run(); err != nil {
		t.Skip("this curl cannot read file:// URLs")
	}
	script := strings.Replace(readSkillsSh(t), `RAW="https://raw.githubusercontent.com/${REPO}/main"`, `RAW="file://`+filepath.ToSlash(repo)+`"`, 1)
	if !strings.Contains(script, "file://") {
		t.Fatal("could not point skills.sh at the local repository")
	}
	scriptPath := filepath.Join(t.TempDir(), "skills.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	home := t.TempDir()
	s := voiceAgent(t)
	dir := filepath.Join(home, ".claude", "skills", s.dirName)
	mine := writeFolderFile(t, dir, "my-notes.md", "mine\n")
	for _, selector := range []string{"voice-agent", "cli"} {
		cmd := exec.Command("sh", scriptPath, selector)
		cmd.Env = append(os.Environ(), "HOME="+home)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("skills.sh %s: %v\n%s", selector, err, out)
		}
	}
	wantSkillFiles(t, dir, s)
	cli, _ := lookupSkill("cli")
	wantSkillFiles(t, filepath.Join(home, ".claude", "skills", cli.dirName), cli)
	if !fileIs(t, mine, "mine\n") {
		t.Error("skills.sh removed a file the user added")
	}
	entries, _ := os.ReadDir(filepath.Join(home, ".claude", "skills"))
	if len(entries) != 2 {
		t.Errorf("the skills folder holds %d entries, want 2: a stage folder was left", len(entries))
	}
}
