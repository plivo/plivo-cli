package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Digest is the sha256 of a skill file with CRLF read as LF, so a copy a Windows
// checkout converted still matches the version it came from. `plivo skill update`
// compares an installed file with the digests of the versions released, and
// tools/skillhashes writes them into cmd/skill_hashes.go.
func Digest(b []byte) string {
	sum := sha256.Sum256([]byte(strings.ReplaceAll(string(b), "\r\n", "\n")))
	return hex.EncodeToString(sum[:])
}
