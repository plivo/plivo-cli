package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/plivo/plivo-cli/skills"
)

// Every version of every file counts, whichever files the other versions had.
func TestFileDigests_addKeepsEveryVersionOfEveryFile(t *testing.T) {
	d := fileDigests{}
	d.add(map[string]string{"SKILL.md": "v1\n", "references/a.md": "a\n"})
	d.add(map[string]string{"SKILL.md": "v2\n", "references/c.md": "c\n"}) // a.md dropped, c.md added
	d.add(map[string]string{"SKILL.md": "v1\r\n"})                         // CRLF reads as LF

	want := map[string][]string{
		"SKILL.md":        {skills.Digest([]byte("v1\n")), skills.Digest([]byte("v2\n"))},
		"references/a.md": {skills.Digest([]byte("a\n"))},
		"references/c.md": {skills.Digest([]byte("c\n"))},
	}
	if len(d) != len(want) {
		t.Fatalf("paths = %d, want %d: %v", len(d), len(want), d)
	}
	for p, digests := range want {
		for _, h := range digests {
			if !d[p][h] {
				t.Errorf("%s: missing digest %s", p, h)
			}
		}
		if len(d[p]) != len(digests) {
			t.Errorf("%s: %d digests, want %d (CRLF must not make a second one)", p, len(d[p]), len(digests))
		}
	}
}

// gitIn runs git in the current directory, with no global config or hooks.
func gitIn(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeIn(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The digests of a folder skill come from every commit of its history, per file
// path: a file a later commit dropped keeps its digests, and one path's digests
// are never another's.
func TestFolderHistory_collectsEveryVersionOfEveryFileByPath(t *testing.T) {
	t.Chdir(t.TempDir())
	gitIn(t, "init", "-q", "-b", "main")
	const dir = "skills/plivo-x"
	writeIn(t, dir+"/SKILL.md", "v1\n")
	writeIn(t, dir+"/references/a.md", "a1\n")
	gitIn(t, "add", ".")
	gitIn(t, "commit", "-q", "-m", "v1")
	writeIn(t, dir+"/SKILL.md", "v2\n")
	writeIn(t, dir+"/references/c.md", "c1\n")
	if err := os.Remove(dir + "/references/a.md"); err != nil {
		t.Fatal(err)
	}
	gitIn(t, "add", "-A", ".")
	gitIn(t, "commit", "-q", "-m", "v2: a.md dropped, c.md added")

	got, err := folderHistory("main", dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"SKILL.md":        {"v1\n", "v2\n"},
		"references/a.md": {"a1\n"},
		"references/c.md": {"c1\n"},
	}
	if len(got) != len(want) {
		t.Fatalf("paths = %v, want %d", got, len(want))
	}
	for p, contents := range want {
		if len(got[p]) != len(contents) {
			t.Errorf("%s: %d digests, want %d: %v", p, len(got[p]), len(contents), got[p])
		}
		for _, c := range contents {
			if !got[p][skills.Digest([]byte(c))] {
				t.Errorf("%s: missing the digest of %q", p, c)
			}
		}
	}

	if _, err := folderHistory("main", "skills/plivo-absent"); err != nil {
		t.Errorf("a folder ref does not have yet is no versions, not an error: %v", err)
	}
}
