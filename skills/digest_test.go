package skills

import "testing"

func TestDigest(t *testing.T) {
	// Computed outside Go: sha256 of "a\n".
	const want = "87428fc522803d31065e7bce3cf03fe475096631e5e07bbd7a0fde60c4cf25c7"
	if got := Digest([]byte("a\n")); got != want {
		t.Errorf("digest = %s, want %s", got, want)
	}
	if got := Digest([]byte("a\r\n")); got != want {
		t.Error("CRLF must read as LF")
	}
	if Digest([]byte("b\n")) == want {
		t.Error("different content must change the digest")
	}
}
