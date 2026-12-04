package skills

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// referenceName finds a reference file a SKILL.md names, with or without its
// references/ prefix.
var referenceName = regexp.MustCompile(`\b([a-z][a-z0-9-]*\.md)\b`)

// embeddedDirs lists the embedded skill folders, sorted.
func embeddedDirs(t testing.TB) []string {
	t.Helper()
	entries, err := embedded.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	return dirs
}

// skillMD returns the embedded SKILL.md of one skill folder.
func skillMD(t testing.TB, dir string) string {
	t.Helper()
	files, err := Files(dir)
	if err != nil {
		t.Fatal(err)
	}
	return files["SKILL.md"]
}

// A broken //go:embed can yield an empty set rather than a build failure, so
// assert every skill folder is actually there, opens with the YAML frontmatter
// that names it, and that the name matches its folder (the name an agent matches
// the skill by is also the folder `plivo skill install` writes).
func TestSkillsEmbedded(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "plivo-") {
			want = append(want, e.Name())
		}
	}
	if got := embeddedDirs(t); len(want) == 0 || !slices.Equal(got, want) {
		t.Fatalf("embedded skill folders = %v, want the plivo-* folders on disk %v", got, want)
	}
	for _, dir := range want {
		md := skillMD(t, dir)
		if want := "---\nname: " + dir + "\n"; !strings.HasPrefix(md, want) {
			t.Errorf("%s: skill must open with %q, got %.40q", dir, want, md)
		}
	}
}

// //go:embed leaves out files named with a leading "." or "_", so a reference
// file called that would be on disk but missing from the binary and from every
// install. Every file under a skill folder must be embedded.
func TestEmbeddedFilesMatchDisk(t *testing.T) {
	for _, dir := range embeddedDirs(t) {
		embeddedFiles, err := Files(dir)
		if err != nil {
			t.Fatal(err)
		}
		onDisk := map[string]bool{}
		err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(dir, path)
			onDisk[filepath.ToSlash(rel)] = true
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		for rel := range onDisk {
			if _, ok := embeddedFiles[rel]; !ok {
				t.Errorf("%s/%s is on disk but not embedded; rename it without a leading . or _", dir, rel)
			}
		}
		for rel := range embeddedFiles {
			if !onDisk[rel] {
				t.Errorf("%s/%s is embedded but not on disk", dir, rel)
			}
		}
	}
}

// Every reference file a folder skill's SKILL.md sends the agent to must ship
// with it, or the agent follows a pointer into nothing.
func TestSkillReferencesExist(t *testing.T) {
	for _, dir := range embeddedDirs(t) {
		files, err := Files(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 1 {
			continue // a single-file skill has nothing to point at
		}
		for _, m := range referenceName.FindAllStringSubmatch(files["SKILL.md"], -1) {
			if _, ok := files["references/"+m[1]]; !ok {
				t.Errorf("%s/SKILL.md names %s, which the skill does not ship in references/", dir, m[1])
			}
		}
	}
}

// The CX agents skill leans on a few parts an agent depends on: the discovery
// endpoint the whole skill is built around, where source handles come from, the
// preflight check, and the resource key.
func TestCXAgentsSkillKeepsItsKeyParts(t *testing.T) {
	cx := skillMD(t, "plivo-cx-agents")
	if len(cx) < 2000 {
		t.Fatalf("the CX agents skill is empty or truncated: %d bytes", len(cx))
	}
	for _, must := range []string{
		"/AgentFlowNode/", // the discovery endpoint the skill is built around
		"output_states",   // where source handles come from
		"Preflight check", // the validator section
		"agent_uuid",      // the resource key
		"new UUID v4",     // the caller sets every node id
	} {
		if !strings.Contains(cx, must) {
			t.Errorf("the CX agents skill is missing %q", must)
		}
	}
}
