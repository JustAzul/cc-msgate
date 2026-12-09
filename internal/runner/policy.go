package runner

import (
	"fmt"
	"time"

	"github.com/JustAzul/cc-msgate/internal/provider"
)

// DefaultWaits are the waits before the second to the tenth attempt of one
// candidate after a transient failure.
var DefaultWaits = []time.Duration{
	5 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second, 120 * time.Second,
	240 * time.Second, 480 * time.Second, 960 * time.Second, 1920 * time.Second,
}

// What the call does after an attempt.
const (
	actionDone     = "done"     // the attempt succeeded: the call ends with it
	actionRetry    = "retry"    // the same candidate again, after a wait
	actionFallback = "fallback" // the next candidate, at once
	actionSkip     = "skip"     // the candidate was not tried: its provider is held unavailable
	actionStop     = "stop"     // the call fails with this attempt
)

// attemptEnd is how one attempt ended, as the policy reads it.
type attemptEnd struct {
	ok        bool // the provider exited 0
	timedOut  bool // the call's deadline ended it
	signalled bool // a cancel or a signal ended it
	missing   bool // the provider's binary could not be started
	class     provider.FailureClass
}

// step is what the policy chose after an attempt.
type step struct {
	action string
	wait   time.Duration // before the next attempt, on a retry
	note   string        // why the call stopped short of the policy's end
}

// decide is the policy of a call that names a fallback chain, after attempt
// number attempt (from 1) of a candidate. A provider that cannot be used now
// sends the call to the next candidate at once; a transient failure retries the
// same candidate after the next of waits, one attempt more than there are
// waits in all; a timeout, a cancel or a request the provider refuses ends the
// call. left is the time to the call's deadline, 0 when it has none: a wait
// that would not end before it is not made.
func decide(e attemptEnd, attempt int, last bool, waits []time.Duration, left time.Duration) step {
	switch {
	case e.ok:
		return step{action: actionDone}
	case e.timedOut, e.signalled, e.class == provider.FailureInvalid:
		return step{action: actionStop}
	case e.missing || e.class.Reason() != "":
		return fallOver(last)
	}

	if attempt > len(waits) {
		return step{action: actionStop, note: fmt.Sprintf("gave up after %d attempts", attempt)}
	}
	wait := waits[attempt-1]
	if left > 0 && wait >= left {
		return step{action: actionStop, note: fmt.Sprintf("the next wait of %s would pass the call's timeout", wait)}
	}
	return step{action: actionRetry, wait: wait}
}

// fallOver moves to the next candidate, or ends the call on the last.
func fallOver(last bool) step {
	if last {
		return step{action: actionStop}
	}
	return step{action: actionFallback}
}
