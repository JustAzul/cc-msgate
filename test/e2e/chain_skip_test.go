package e2e

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// markUntil marks provider unavailable for reason until an hour from now.
func markUntil(t *testing.T, s *sandbox, provider, reason string) {
	t.Helper()
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	if r := s.run("providers", "mark", provider, "--reason", reason, "--until", until); r.code != 0 {
		t.Fatalf("providers mark %s: exit %d stderr %s", provider, r.code, r.stderr)
	}
}

func TestCandidateMarkedUnavailableIsSkippedWithoutAnAttempt(t *testing.T) {
	s := chainSandbox(t)
	rec := s.recordTo()
	markUntil(t, s, "codex", "quota-exhausted")

	r := s.run("exec", "--run-id", "k1", "--fallback", "provider=claude", "q")

	if r.code != 0 {
		t.Fatalf("exit %d stderr %s", r.code, r.stderr)
	}
	attempts := attemptsOf(t, readJSONFile(t, filepath.Join(s.home, "runs", "k1", "state.json")))
	if !reflect.DeepEqual(actionsOf(attempts), []any{"skip", "done"}) {
		t.Fatalf("attempts = %v, want codex skipped and claude done", attempts)
	}
	if note, _ := attempts[0]["note"].(string); !strings.Contains(note, "quota-exhausted") {
		t.Errorf("skip note = %q, want the reason the cache holds", note)
	}
	if _, err := os.Stat(rec); err == nil {
		t.Error("the fake codex ran: a skipped candidate must not start")
	}
}

func TestCallWhoseEveryCandidateIsMarkedUnavailableStartsNothing(t *testing.T) {
	s := chainSandbox(t)
	markUntil(t, s, "codex", "rate-limited")
	markUntil(t, s, "anthropic", "quota-exhausted")

	r := s.run("exec", "--run-id", "k2", "--json", "--fallback", "provider=claude", "q")

	if r.code != 69 {
		t.Fatalf("exit %d, want 69 (stderr %s)", r.code, r.stderr)
	}
	m := r.json(t)
	if m["sdk_status"] != "unavailable" || m["state"] != "failed" || m["provider_exit"] != nil {
		t.Errorf("json = %v", m)
	}
	excerpt, _ := readJSONFile(t, filepath.Join(s.home, "runs", "k2", "state.json"))["error_excerpt"].(string)
	if !strings.Contains(excerpt, "codex") || !strings.Contains(excerpt, "claude") {
		t.Errorf("error_excerpt = %q, want both candidates named", excerpt)
	}
}

func TestAnthropicMarkHoldsTheClaudeProviderBack(t *testing.T) {
	s := chainSandbox(t).set("FAKECODEX_FAIL_STDERR", usageLimitText)
	markUntil(t, s, "anthropic", "rate-limited")

	r := s.run("exec", "--run-id", "k3", "--fallback", "provider=claude", "q")

	if r.code == 0 {
		t.Fatal("the call answered although both candidates were held back")
	}
	attempts := attemptsOf(t, readJSONFile(t, filepath.Join(s.home, "runs", "k3", "state.json")))
	if !reflect.DeepEqual(actionsOf(attempts), []any{"fallback", "skip"}) {
		t.Errorf("attempts = %v, want codex tried then claude skipped", attempts)
	}
}

func TestPrimaryWhoseBinaryIsMissingFallsOver(t *testing.T) {
	onlyClaude := t.TempDir()
	if err := os.Symlink(filepath.Join(fakeDir, "claude"), filepath.Join(onlyClaude, "claude")); err != nil {
		t.Fatal(err)
	}
	s := chainSandbox(t)
	s.path = onlyClaude + string(os.PathListSeparator) + msgateDir

	r := s.run("exec", "--run-id", "k4", "--fallback", "provider=claude", "q")

	if r.code != 0 {
		t.Fatalf("exit %d stderr %s", r.code, r.stderr)
	}
	attempts := attemptsOf(t, readJSONFile(t, filepath.Join(s.home, "runs", "k4", "state.json")))
	if !reflect.DeepEqual(actionsOf(attempts), []any{"fallback", "done"}) || attempts[0]["class"] != "missing" {
		t.Errorf("attempts = %v, want codex missing then claude done", attempts)
	}
}

func TestNativeFlagsWithAFallbackToAnotherProviderAreRefused(t *testing.T) {
	s := chainSandbox(t)

	r := s.run("exec", "--fallback", "provider=claude", "q", "--", "--color", "never")

	if r.code != 2 || !strings.Contains(r.stderr, "native flags") {
		t.Errorf("exit %d stderr %q, want 2 refusing the native flags", r.code, r.stderr)
	}
}

func TestClaudeErrorResultFailsTheRunEvenOnExitZero(t *testing.T) {
	s := chainSandbox(t).set("FAKECLAUDE_FIXTURE", claudeFixture("error-rate-limit"))

	r := s.run("exec", "--provider", "claude", "--run-id", "k5", "--json", "q")

	if r.code != 1 {
		t.Fatalf("exit %d, want 1 (stderr %s)", r.code, r.stderr)
	}
	state := readJSONFile(t, filepath.Join(s.home, "runs", "k5", "state.json"))
	if state["state"] != "failed" || !strings.Contains(state["error_excerpt"].(string), "hit your limit") {
		t.Errorf("state = %v", state)
	}
}

func TestClaudeReviewSendsTheProviderWrittenPrompt(t *testing.T) {
	s := chainSandbox(t)
	rec := s.set("FAKECLAUDE_RECORD", filepath.Join(t.TempDir(), "claude.json")).env["FAKECLAUDE_RECORD"]

	r := s.run("review", "--provider", "claude", "--run-id", "k6", "--base", "main")

	if r.code != 0 {
		t.Fatalf("exit %d stderr %s", r.code, r.stderr)
	}
	if got := readRecord(t, rec); !strings.Contains(got.Stdin, "git diff main...HEAD") {
		t.Errorf("claude read %q on stdin, want a prompt naming the diff to fetch", got.Stdin)
	}
	if got := readFile(t, filepath.Join(s.home, "runs", "k6", "output.md")); got != claudeAnswer {
		t.Errorf("output.md = %q", got)
	}
}
