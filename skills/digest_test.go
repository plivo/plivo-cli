package skills

import "testing"

func TestFolderDigest(t *testing.T) {
	if got := FolderDigest(map[string]string{"SKILL.md": "a\n"}); got != Digest([]byte("a\n")) {
		t.Errorf("a skill that is only a SKILL.md must keep its single-file digest, got %s", got)
	}
	files := map[string]string{"SKILL.md": "a\n", "references/b.md": "b\n"}
	// Computed outside Go: sha256 over "<path>\x00<file digest>\n" in path order.
	const want = "bd9ff7d3a35dc92eb80d355fbe8ac2c39f1f1eb6548708286666924da6fd9c27"
	if got := FolderDigest(files); got != want {
		t.Errorf("folder digest = %s, want %s", got, want)
	}
	if got := FolderDigest(map[string]string{"SKILL.md": "a\r\n", "references/b.md": "b\r\n"}); got != want {
		t.Error("CRLF must read as LF in a folder digest too")
	}
	if FolderDigest(map[string]string{"SKILL.md": "a\n", "references/c.md": "b\n"}) == want {
		t.Error("a renamed file must change the digest")
	}
}
