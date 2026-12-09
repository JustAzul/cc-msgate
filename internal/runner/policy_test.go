package runner

import (
	"testing"
	"time"

	"github.com/JustAzul/cc-msgate/internal/provider"
)

// The waits the owner asked for between attempts of one candidate, in seconds.
var ownerWaits = []int{5, 15, 30, 60, 120, 240, 480, 960, 1920}

func TestDefaultWaitsAreTheOwnersSchedule(t *testing.T) {
	if len(DefaultWaits) != len(ownerWaits) {
		t.Fatalf("DefaultWaits has %d waits, want %d", len(DefaultWaits), len(ownerWaits))
	}
	for i, s := range ownerWaits {
		if DefaultWaits[i] != time.Duration(s)*time.Second {
			t.Errorf("wait %d = %s, want %ds", i+1, DefaultWaits[i], s)
		}
	}
}

func TestDecide(t *testing.T) {
	noDeadline := time.Duration(0)
	cases := []struct {
		name    string
		ended   attemptEnd
		attempt int
		last    bool
		left    time.Duration // 0: the call has no deadline
		want    string
		wantW   time.Duration
	}{
		{"success ends the call", attemptEnd{ok: true}, 1, false, noDeadline, actionDone, 0},
		{"timeout is never retried", attemptEnd{timedOut: true}, 1, false, noDeadline, actionStop, 0},
		{"cancel is never retried", attemptEnd{signalled: true}, 1, false, noDeadline, actionStop, 0},
		{"rate limit falls over", attemptEnd{class: provider.FailureRateLimit}, 1, false, noDeadline, actionFallback, 0},
		{"quota falls over", attemptEnd{class: provider.FailureQuota}, 1, false, noDeadline, actionFallback, 0},
		{"auth falls over", attemptEnd{class: provider.FailureAuth}, 1, false, noDeadline, actionFallback, 0},
		{"missing binary falls over", attemptEnd{missing: true, class: provider.FailureOther}, 1, false, noDeadline, actionFallback, 0},
		{"quota on the last candidate fails the call", attemptEnd{class: provider.FailureQuota}, 1, true, noDeadline, actionStop, 0},
		{"invalid request fails the call", attemptEnd{class: provider.FailureInvalid}, 1, false, noDeadline, actionStop, 0},
		{"transient failure waits 5s first", attemptEnd{class: provider.FailureOther}, 1, false, noDeadline, actionRetry, 5 * time.Second},
		{"transient failure waits 15s second", attemptEnd{class: provider.FailureOther}, 2, true, noDeadline, actionRetry, 15 * time.Second},
		{"ninth transient failure waits 1920s", attemptEnd{class: provider.FailureOther}, 9, false, noDeadline, actionRetry, 1920 * time.Second},
		{"tenth transient failure fails the call", attemptEnd{class: provider.FailureOther}, 10, false, noDeadline, actionStop, 0},
		{"a wait that fits the deadline is made", attemptEnd{class: provider.FailureOther}, 1, false, 6 * time.Second, actionRetry, 5 * time.Second},
		{"a wait past the deadline is not made", attemptEnd{class: provider.FailureOther}, 1, false, 4 * time.Second, actionStop, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := decide(c.ended, c.attempt, c.last, DefaultWaits, c.left)
			if got.action != c.want || got.wait != c.wantW {
				t.Errorf("decide = %s wait %s, want %s wait %s", got.action, got.wait, c.want, c.wantW)
			}
		})
	}
}

func TestDecideSaysWhyItStopped(t *testing.T) {
	past := decide(attemptEnd{class: provider.FailureOther}, 1, false, DefaultWaits, 4*time.Second)
	if past.note == "" {
		t.Error("a retry stopped by the deadline carries no note")
	}
	spent := decide(attemptEnd{class: provider.FailureOther}, 10, false, DefaultWaits, 0)
	if spent.note == "" {
		t.Error("a retry stopped after the last attempt carries no note")
	}
}
