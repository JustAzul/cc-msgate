package e2e

import (
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	usageLimitText = "You've hit your usage limit.\n"
	quotaText      = "Quota exceeded. Check your plan and billing details.\n"
	resetText      = "stream error: connection reset by peer\n"
)

// claudeAnswer is what the fake claude's exec-ok fixture answers.
const claudeAnswer = "No issues found."

// chainSandbox runs the fake codex and the fake claude, both answering, with
// waits between attempts cut a thousandfold, so the retry schedule runs in
// milliseconds.
func chainSandbox(t *testing.T) *sandbox {
	return newSandbox(t).set("FAKECODEX_FIXTURE", fixture("exec-ok")).set("FAKECLAUDE_FIXTURE", claudeFixture("exec-ok")).
		set("MSGATE_TEST_RETRY_WAIT_DIVISOR", "1000")
}

// failFirstRuns makes the first n turns of the fake fail with text on stderr.
func (s *sandbox) failFirstRuns(n int, text string) *sandbox {
	return s.set("FAKECODEX_FAIL_STDERR", text).set("FAKECODEX_FAIL_RUNS", strconv.Itoa(n)).
		set("FAKECODEX_COUNTER", filepath.Join(s.t.TempDir(), "count"))
}

func attemptsOf(t *testing.T, m map[string]any) []map[string]any {
	t.Helper()
	raw, _ := m["attempts"].([]any)
	var out []map[string]any
	for _, a := range raw {
		out = append(out, a.(map[string]any))
	}
	return out
}

func actionsOf(attempts []map[string]any) []any {
	var out []any
	for _, a := range attempts {
		out = append(out, a["action"])
	}
	return out
}

// rateLimitedPrimary runs a call whose primary, codex, is rate-limited and
// whose fallback, claude, answers, and returns the run's state.
func rateLimitedPrimary(t *testing.T) (*sandbox, map[string]any) {
	t.Helper()
	s := chainSandbox(t).set("FAKECODEX_FAIL_STDERR", usageLimitText)
	r := s.run("exec", "--run-id", "c1", "--model", "gpt-a", "--fallback", "provider=claude,model=opus,effort=low", "q")
	if r.code != 0 {
		t.Fatalf("exit %d stderr %s", r.code, r.stderr)
	}
	return s, readJSONFile(t, filepath.Join(s.home, "runs", "c1", "state.json"))
}

func TestRateLimitedPrimaryFallsOverToTheNextCandidateAtOnce(t *testing.T) {
	s, state := rateLimitedPrimary(t)

	if got := readFile(t, filepath.Join(s.home, "runs", "c1", "output.md")); got != claudeAnswer {
		t.Errorf("output.md = %q, want the fallback's answer", got)
	}
	attempts := attemptsOf(t, state)
	if !reflect.DeepEqual(actionsOf(attempts), []any{"fallback", "done"}) {
		t.Fatalf("state attempts = %v, want fallback then done", state["attempts"])
	}
	if attempts[0]["provider"] != "codex" || attempts[0]["class"] != "rate-limit" || attempts[1]["provider"] != "claude" {
		t.Errorf("attempts = %v", attempts)
	}
	if state["provider"] != "claude" {
		t.Errorf("state provider = %v", state["provider"])
	}
}

func TestFallbackRecordNamesTheCandidateThatAnswered(t *testing.T) {
	s, _ := rateLimitedPrimary(t)

	rec := oneRecord(t, s.home)

	if rec["provider"] != "claude" || rec["model"] != "opus" || rec["effort"] != "low" || rec["outcome"] != "ok" {
		t.Errorf("telemetry provider/model/effort/outcome = %v/%v/%v/%v, want the fallback's", rec["provider"], rec["model"], rec["effort"], rec["outcome"])
	}
	if usage, _ := rec["usage"].(map[string]any); usage["output_tokens"] == nil || usage["output_tokens"] == float64(0) {
		t.Errorf("telemetry usage = %v, want the fallback's", rec["usage"])
	}
	if reason, _ := rec["fallback_reason"].(string); !strings.Contains(reason, "rate-limit") {
		t.Errorf("telemetry fallback_reason = %v", rec["fallback_reason"])
	}
	if len(attemptsOf(t, rec)) != 2 {
		t.Errorf("telemetry attempts = %v", rec["attempts"])
	}
}

func TestFallbackMovesTheConversationToTheCandidateThatAnswered(t *testing.T) {
	s, state := rateLimitedPrimary(t)

	conv := readJSONFile(t, filepath.Join(s.home, "conversations", state["conversation_id"].(string)+".json"))

	if conv["provider"] != "claude" || conv["provider_session_id"] != nil {
		t.Errorf("conversation provider/session = %v/%v, want claude with no session", conv["provider"], conv["provider_session_id"])
	}
	if defaults := conv["defaults"].(map[string]any); defaults["model"] != "opus" || defaults["effort"] != "low" {
		t.Errorf("conversation defaults = %v, want the candidate that answered", defaults)
	}
}

func TestStatusShowsTheAttemptsAndTheProviderThatRanLast(t *testing.T) {
	s, _ := rateLimitedPrimary(t)

	m := s.run("status", "c1", "--json").json(t)

	if m["provider"] != "claude" || !reflect.DeepEqual(actionsOf(attemptsOf(t, m)), []any{"fallback", "done"}) {
		t.Errorf("status = %v, want provider claude and both attempts", m)
	}
}

func TestStatusTextNamesTheFallback(t *testing.T) {
	s, _ := rateLimitedPrimary(t)

	r := s.run("status", "c1")

	if !strings.Contains(r.stdout, "claude") || !strings.Contains(r.stdout, "rate-limit") {
		t.Errorf("status text = %q, want the provider that answered and why the primary was left", r.stdout)
	}
}

func TestRunsShowsTheChainOfARun(t *testing.T) {
	s, _ := rateLimitedPrimary(t)

	r := s.run("runs", "--all")

	if !strings.Contains(r.stdout, `"provider":"claude"`) || !strings.Contains(r.stdout, `"fallback_reason":"codex/gpt-a: rate-limit"`) ||
		!strings.Contains(r.stdout, `"attempts":[`) {
		t.Errorf("runs = %s, want the provider that answered, the fallback reason and the attempts", r.stdout)
	}
}

func TestStatsCountsTheRunUnderTheProviderThatAnswered(t *testing.T) {
	s, _ := rateLimitedPrimary(t)

	m := s.run("stats", "--all", "--json").json(t)

	byProvider, _ := m["usage_by_provider"].(map[string]any)
	if _, ok := byProvider["claude"]; !ok {
		t.Errorf("usage_by_provider = %v, want a claude entry", m["usage_by_provider"])
	}
}

func TestConversationThatEndedOnClaudeIsNotResumable(t *testing.T) {
	s, state := rateLimitedPrimary(t)

	r := s.run("send", state["conversation_id"].(string), "and then?")

	if r.code != 6 || !strings.Contains(r.stderr, "not resumable") {
		t.Errorf("exit %d stderr %q, want 6 saying the conversation is not resumable", r.code, r.stderr)
	}
}

func TestEveryCandidateOutOfQuotaFailsTheCallNamingEach(t *testing.T) {
	s := chainSandbox(t).set("FAKECODEX_FAIL_STDERR", quotaText).
		set("FAKECLAUDE_FIXTURE", claudeFixture("error-rate-limit")).set("FAKECLAUDE_EXIT", "1")

	r := s.run("exec", "--run-id", "c2", "--json", "--model", "gpt-a", "--fallback", "provider=claude", "q")

	if r.code != 1 {
		t.Fatalf("exit %d, want the last attempt's 1 (stderr %s)", r.code, r.stderr)
	}
	state := readJSONFile(t, filepath.Join(s.home, "runs", "c2", "state.json"))
	if !reflect.DeepEqual(actionsOf(attemptsOf(t, state)), []any{"fallback", "stop"}) {
		t.Errorf("attempts = %v", state["attempts"])
	}
	excerpt, _ := state["error_excerpt"].(string)
	for _, want := range []string{"codex/gpt-a: quota", "claude: rate-limit"} {
		if !strings.Contains(excerpt, want) {
			t.Errorf("error_excerpt %q does not name %q", excerpt, want)
		}
	}
}

func TestTransientFailureRetriesTheSameCandidate(t *testing.T) {
	s := chainSandbox(t).failFirstRuns(1, resetText)

	r := s.run("exec", "--run-id", "c3", "--model", "gpt-a", "--fallback", "provider=codex,model=gpt-b", "q")

	if r.code != 0 {
		t.Fatalf("exit %d stderr %s", r.code, r.stderr)
	}
	attempts := attemptsOf(t, readJSONFile(t, filepath.Join(s.home, "runs", "c3", "state.json")))
	if !reflect.DeepEqual(actionsOf(attempts), []any{"retry", "done"}) {
		t.Fatalf("attempts = %v", attempts)
	}
	if attempts[0]["wait_s"] != float64(5) || attempts[1]["model"] != "gpt-a" || attempts[1]["attempt"] != float64(2) {
		t.Errorf("attempts = %v, want the same model retried after 5 s", attempts)
	}
}

func TestTransientFailureGivesUpAfterTenAttempts(t *testing.T) {
	s := chainSandbox(t).set("FAKECODEX_FAIL_STDERR", resetText).set("MSGATE_TEST_RETRY_WAIT_DIVISOR", "100000")

	r := s.run("exec", "--run-id", "c4", "--model", "gpt-a", "--fallback", "provider=codex,model=gpt-b", "q")

	if r.code != 1 {
		t.Fatalf("exit %d, want 1 (stderr %s)", r.code, r.stderr)
	}
	attempts := attemptsOf(t, readJSONFile(t, filepath.Join(s.home, "runs", "c4", "state.json")))
	var waits []any
	for _, a := range attempts {
		if a["model"] != "gpt-a" {
			t.Errorf("attempt %v left the primary on a transient failure", a)
		}
		if w, ok := a["wait_s"]; ok {
			waits = append(waits, w)
		}
	}
	want := []any{5.0, 15.0, 30.0, 60.0, 120.0, 240.0, 480.0, 960.0, 1920.0}
	if len(attempts) != 10 || !reflect.DeepEqual(waits, want) {
		t.Fatalf("%d attempts with waits %v, want 10 with %v", len(attempts), waits, want)
	}
	if attempts[len(attempts)-1]["action"] != "stop" {
		t.Errorf("last attempt = %v, want stop", attempts[len(attempts)-1])
	}
}

func TestRetryThatWouldPassTheTimeoutIsNotMade(t *testing.T) {
	s := chainSandbox(t).set("FAKECODEX_FAIL_STDERR", resetText)

	r := s.run("exec", "--run-id", "c5", "--timeout", "10", "--fallback", "provider=codex,model=gpt-b", "q")

	if r.code != 1 {
		t.Fatalf("exit %d, want 1 (stderr %s)", r.code, r.stderr)
	}
	state := readJSONFile(t, filepath.Join(s.home, "runs", "c5", "state.json"))
	attempts := attemptsOf(t, state)
	if !reflect.DeepEqual(actionsOf(attempts), []any{"retry", "stop"}) {
		t.Fatalf("attempts = %v, want one retry (5 s fits 10 s) then a stop (15 s does not)", attempts)
	}
	if note, _ := attempts[1]["note"].(string); !strings.Contains(note, "timeout") {
		t.Errorf("stop note = %q, want it to name the timeout", note)
	}
	if excerpt, _ := state["error_excerpt"].(string); !strings.Contains(excerpt, "timeout") {
		t.Errorf("error_excerpt = %q, want it to say the timeout stopped the retries", excerpt)
	}
}

func TestTimeoutIsNeverRetried(t *testing.T) {
	s := chainSandbox(t).set("FAKECODEX_SLEEP_MS", "5000")

	r := s.run("exec", "--run-id", "c6", "--timeout", "1", "--fallback", "provider=codex,model=gpt-b", "q")

	if r.code != 124 {
		t.Fatalf("exit %d, want 124 (stderr %s)", r.code, r.stderr)
	}
	attempts := attemptsOf(t, readJSONFile(t, filepath.Join(s.home, "runs", "c6", "state.json")))
	if !reflect.DeepEqual(actionsOf(attempts), []any{"stop"}) {
		t.Errorf("attempts = %v, want one stopped attempt", attempts)
	}
}

// The timeout bounds the whole call, so an attempt after a retry gets only what
// the earlier attempt and the wait left of it.
func TestTimeoutCountsFromTheStartOfTheCallAcrossRetries(t *testing.T) {
	s := chainSandbox(t).failFirstRuns(1, resetText).set("FAKECODEX_SLEEP_MS", "30000").
		set("MSGATE_TEST_RETRY_WAIT_DIVISOR", "2")

	r := s.run("exec", "--run-id", "c8", "--timeout", "8", "--fallback", "provider=claude", "q")

	if r.code != 124 {
		t.Fatalf("exit %d, want 124 (stderr %s)", r.code, r.stderr)
	}
	attempts := attemptsOf(t, readJSONFile(t, filepath.Join(s.home, "runs", "c8", "state.json")))
	if !reflect.DeepEqual(actionsOf(attempts), []any{"retry", "stop"}) || attempts[1]["class"] != "timeout" {
		t.Fatalf("attempts = %v, want a retry then a stop on the timeout", attempts)
	}
	// 8 s less the first attempt and its 2.5 s wait: well under 7 s, where an
	// attempt timed from its own start would run the whole 8 s.
	if took, _ := attempts[1]["duration_ms"].(float64); took >= 7000 {
		t.Errorf("the second attempt ran %v ms, want it cut at the call's deadline", took)
	}
}

func TestCallWithNoFallbackRunsOnceAndRecordsNoAttempts(t *testing.T) {
	s := chainSandbox(t).failFirstRuns(1, resetText)

	r := s.run("exec", "--run-id", "c7", "q")

	if r.code != 1 {
		t.Fatalf("exit %d, want the one attempt's 1 (stderr %s)", r.code, r.stderr)
	}
	state := readJSONFile(t, filepath.Join(s.home, "runs", "c7", "state.json"))
	for _, key := range []string{"attempts", "provider"} {
		if _, ok := state[key]; ok {
			t.Errorf("state of a call with no chain has %s: %v", key, state[key])
		}
	}
	rec := oneRecord(t, s.home)
	for _, key := range []string{"attempts", "fallback_reason"} {
		if _, ok := rec[key]; ok {
			t.Errorf("record of a call with no chain has %s: %v", key, rec[key])
		}
	}
}

func TestBackgroundJobFollowsTheChain(t *testing.T) {
	s := chainSandbox(t).set("FAKECODEX_FAIL_STDERR", usageLimitText)

	admitJob(t, s, "c8", "--fallback", "provider=claude", "q")
	state := waitForState(t, s, "c8", "terminal", func(m map[string]any) bool { return m["state"] == "done" || m["state"] == "failed" })

	if state["state"] != "done" || !reflect.DeepEqual(actionsOf(attemptsOf(t, state)), []any{"fallback", "done"}) {
		t.Errorf("state = %v", state)
	}
}

func TestCancelDuringAWaitEndsTheRunCancelled(t *testing.T) {
	s := chainSandbox(t).set("FAKECODEX_FAIL_STDERR", resetText).set("MSGATE_TEST_RETRY_WAIT_DIVISOR", "1")

	admitJob(t, s, "c9", "--fallback", "provider=codex,model=gpt-b", "q")
	waitForState(t, s, "c9", "a retry wait", func(m map[string]any) bool { return len(attemptsOf(t, m)) == 1 })
	start := time.Now()

	s.run("cancel", "c9")
	state := waitForState(t, s, "c9", "terminal", func(m map[string]any) bool { return m["state"] == "cancelled" || m["state"] == "failed" })

	if state["state"] != "cancelled" {
		t.Errorf("state = %v, want cancelled", state["state"])
	}
	if waited := time.Since(start); waited > 4*time.Second {
		t.Errorf("the cancel took %s, want it to cut the 5 s wait short", waited)
	}
}
