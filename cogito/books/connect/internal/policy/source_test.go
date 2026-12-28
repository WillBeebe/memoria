package policy

import (
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
)

func TestSource(t *testing.T) {
	source, err := os.ReadFile("../../policy.fari")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(source)) != SourceSHA256 {
		t.Fatal("regenerate policy from policy.fari")
	}
}
