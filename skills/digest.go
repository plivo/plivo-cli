package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Digest is the sha256 of a skill file with CRLF read as LF, so a copy a Windows
// checkout converted still matches the version it came from.
func Digest(b []byte) string {
	sum := sha256.Sum256([]byte(strings.ReplaceAll(string(b), "\r\n", "\n")))
	return hex.EncodeToString(sum[:])
}

// FolderDigest is the digest of a skill's files, by path inside its folder. A
// skill that is only a SKILL.md digests as that file does, which keeps every hash
// a release recorded before skills had folders valid. Otherwise it is the sha256
// of each file's path and digest, in path order.
//
// `plivo skill update` compares installed copies with it, and tools/skillhashes
// writes the same digest for every released version into cmd/skill_hashes.go.
func FolderDigest(files map[string]string) string {
	if md, ok := files["SKILL.md"]; ok && len(files) == 1 {
		return Digest([]byte(md))
	}
	h := sha256.New()
	for _, p := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(h, "%s\x00%s\n", p, Digest([]byte(files[p])))
	}
	return hex.EncodeToString(h.Sum(nil))
}
