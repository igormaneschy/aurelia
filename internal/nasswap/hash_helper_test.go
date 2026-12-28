package nasswap

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sha256Hex is the reference digest used by the tests; fileSHA256 must agree with it.
func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestSha256HexMatchesKnownVectors(t *testing.T) {
	cases := map[string]string{
		"":    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		"abc": "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
	}
	for in, want := range cases {
		if got := sha256Hex([]byte(in)); got != want {
			t.Fatalf("sha256(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestFileSHA256AgreesWithReferenceOnLargeContent(t *testing.T) {
	content := strings.Repeat("aurelia-binary-", 1<<16) // about 1 MiB, several read chunks
	path := filepath.Join(t.TempDir(), "large.bin")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := fileSHA256(path)
	if err != nil {
		t.Fatalf("fileSHA256: %v", err)
	}
	if want := sha256Hex([]byte(content)); got != want {
		t.Fatalf("fileSHA256 = %s, want %s", got, want)
	}
}

func TestFileSHA256ReportsMissingFile(t *testing.T) {
	if _, err := fileSHA256(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Fatal("fileSHA256 of a missing file returned no error")
	}
}
