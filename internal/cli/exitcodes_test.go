package cli

import (
	"testing"

	"github.com/JustAzul/cc-msgate/internal/runner"
)

// Exit 69 is the runner's for a call whose every candidate was skipped as
// unavailable; the CLI lists it with the runner's sdk_status.
func TestExitUnavailableIsListedWithItsStatus(t *testing.T) {
	if runner.ExitUnavailable != 69 {
		t.Errorf("runner.ExitUnavailable = %d, want 69", runner.ExitUnavailable)
	}
	if got := sdkStatusFor(runner.ExitUnavailable); got != runner.SDKStatusUnavailable {
		t.Errorf("sdkStatusFor(69) = %q, want %q", got, runner.SDKStatusUnavailable)
	}
}
