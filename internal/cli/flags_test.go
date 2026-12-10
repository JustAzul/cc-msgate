package cli

import (
	"strings"
	"testing"
)

// A timeout too long for a time.Duration would wrap to a negative one, which
// reads as no limit at all; it is refused instead.
func TestTimeoutFlagRefusesSecondsPastWhatADurationHolds(t *testing.T) {
	var seconds int
	f := timeoutFlag{&seconds}

	if err := f.Set("9223372036"); err != nil || seconds != 9223372036 {
		t.Errorf("the longest timeout a duration holds: seconds %d, err %v", seconds, err)
	}
	for _, raw := range []string{"9223372037", "10000000000"} {
		err := f.Set(raw)
		if err == nil || !strings.Contains(err.Error(), "at most 9223372036") {
			t.Errorf("Set(%q) = %v, want a refusal naming the most it takes", raw, err)
		}
	}
}
