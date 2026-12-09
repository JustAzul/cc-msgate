package claude_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// fakeBinDir is a directory holding the fake Claude (internal/testutil/fakeclaude)
// as an executable named claude; TestMain builds it once.
var fakeBinDir string

func TestMain(m *testing.M) {
	os.Exit(runWithFakeClaude(m))
}

func runWithFakeClaude(m *testing.M) int {
	dir, err := os.MkdirTemp("", "fakeclaude-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	build := exec.Command("go", "build", "-trimpath", "-o", filepath.Join(dir, "claude"),
		"github.com/JustAzul/cc-msgate/internal/testutil/fakeclaude")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build fakeclaude: %v\n%s", err, out)
		return 1
	}
	fakeBinDir = dir
	return m.Run()
}
