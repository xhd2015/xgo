package trap_skip_patches

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedPatchesHaveTrapSkipImpl(t *testing.T) {
	for _, ver := range []string{"go1.24", "go1.25", "go1.26", "go1.27"} {
		p := filepath.Join("..", "..", "..", "patches", ver, "src", "runtime", "xgo_trap.go")
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		content := string(data)
		for _, want := range []string{
			"func XgoTrapOn(flag *uint32) bool",
			"func XgoSetTrapSkip(skip bool)",
			`internal/runtime/atomic`,
		} {
			if !strings.Contains(content, want) {
				t.Errorf("%s: missing %q", ver, want)
			}
		}
	}
}
