package cli

import "testing"

// A timeout too long for a time.Duration would wrap to a negative one, which
// reads as no limit at all; it is refused, and the value already set stays.
func TestTimeoutFlagRefusesSecondsPastWhatADurationHolds(t *testing.T) {
	var seconds int
	f := timeoutFlag{&seconds}

	if err := f.Set("9223372036"); err != nil || seconds != 9223372036 {
		t.Errorf("the longest timeout a duration holds: seconds %d, err %v", seconds, err)
	}
	for _, raw := range []string{"9223372037", "10000000000"} {
		if err := f.Set(raw); err == nil {
			t.Errorf("Set(%q) was accepted, want it refused", raw)
		}
		if seconds != 9223372036 {
			t.Errorf("Set(%q) changed the timeout to %d", raw, seconds)
		}
	}
}
