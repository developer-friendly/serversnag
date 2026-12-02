package buildinfo

import (
	"regexp"
	"testing"
)

func TestExecutableDigestStable(t *testing.T) {
	a, err := ExecutableDigest()
	if err != nil {
		t.Fatal(err)
	}
	b, err := ExecutableDigest()
	if err != nil || a != b || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(a) {
		t.Fatalf("digests %q %q %v", a, b, err)
	}
}
