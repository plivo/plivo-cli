package main

import (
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
