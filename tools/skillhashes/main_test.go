package main

import "testing"

// The same vector is in cmd/skill_folder_test.go: the two digests must agree, or
// `skill update` would call every released copy of a folder skill edited.
func TestFolderDigest(t *testing.T) {
	files := map[string][]byte{"SKILL.md": []byte("a\n"), "references/b.md": []byte("b\n")}
	const want = "bd9ff7d3a35dc92eb80d355fbe8ac2c39f1f1eb6548708286666924da6fd9c27"
	if got := folderDigest(files); got != want {
		t.Errorf("folder digest = %s, want %s", got, want)
	}
	crlf := map[string][]byte{"SKILL.md": []byte("a\r\n"), "references/b.md": []byte("b\r\n")}
	if got := folderDigest(crlf); got != want {
		t.Error("CRLF must read as LF in a folder digest too")
	}
}
