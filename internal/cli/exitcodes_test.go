package cli

import "testing"

// Exit 69 is the runner's for a call whose every candidate was skipped as
// unavailable; its sdk_status is the runner's own.
func TestExitUnavailableIsListedWithItsStatus(t *testing.T) {
	if ExitUnavailable != 69 {
		t.Errorf("ExitUnavailable = %d, want 69", ExitUnavailable)
	}
	if got := sdkStatusFor(ExitUnavailable); got != "unavailable" {
		t.Errorf("sdkStatusFor(69) = %q, want %q", got, "unavailable")
	}
}
