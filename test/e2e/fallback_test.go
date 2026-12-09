package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFallbackFlagRefusesMalformedValues(t *testing.T) {
	cases := []struct{ name, value, wantInError string }{
		{"unknown key", "provider=codex,colour=red", `unknown key "colour"`},
		{"repeated key", "provider=codex,model=a,model=b", `"model" given twice`},
		{"no provider", "model=gpt-b", "needs provider="},
		{"not key=value", "codex", "key=value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newSandbox(t)

			r := s.run("exec", "--fallback", c.value, "q")

			assertFlagError(t, r, "usage: msgate exec ", "msgate: invalid value ")
			if !strings.Contains(r.lastStderrLine(), c.wantInError) {
				t.Errorf("last stderr line %q does not say %q", r.lastStderrLine(), c.wantInError)
			}
		})
	}
}

func TestFallbackToAnUnknownProviderIsAUsageError(t *testing.T) {
	s := newSandbox(t)

	r := s.run("exec", "--fallback", "provider=nosuch", "q")

	if r.code != 2 || !strings.Contains(r.stderr, `unknown provider "nosuch"`) {
		t.Errorf("exit %d stderr %q, want 2 naming the unknown provider", r.code, r.stderr)
	}
}

func TestFallbackThatCannotRunTheCommandIsAUsageError(t *testing.T) {
	s := newSandbox(t)

	r := s.run("exec", "--harness", "lean", "--fallback", "provider=claude", "q")

	if r.code != 2 || !strings.Contains(r.stderr, `fallback 1 (provider "claude")`) || !strings.Contains(r.stderr, "harness") {
		t.Errorf("exit %d stderr %q, want 2 naming fallback 1 and the harness", r.code, r.stderr)
	}
}

func TestSendTakesNoFallback(t *testing.T) {
	s := newSandbox(t)

	r := s.run("send", "c1", "--fallback", "provider=codex", "q")

	assertFlagError(t, r, "usage: msgate send ", "msgate: flag provided but not defined: -fallback")
}

func TestDryRunShowsThePlanOfEveryCandidate(t *testing.T) {
	s := newSandbox(t)

	r := s.run("exec", "--dry-run", "--run-id", "d1", "--model", "gpt-a",
		"--fallback", "provider=codex,model=gpt-b,effort=low", "q")

	if r.code != 0 {
		t.Fatalf("exit %d stderr %s", r.code, r.stderr)
	}
	m := r.json(t)
	fallbacks, _ := m["fallback"].([]any)
	if len(fallbacks) != 1 {
		t.Fatalf("fallback = %v, want one candidate", m["fallback"])
	}
	fb := fallbacks[0].(map[string]any)
	if fb["provider"] != "codex" || fb["model"] != "gpt-b" || fb["effort"] != "low" {
		t.Errorf("fallback = %v", fb)
	}
	argv := strings.Join(toStrings(fb["plan"].(map[string]any)["argv"]), " ")
	if !strings.Contains(argv, "-m gpt-b") || !strings.Contains(argv, "model_reasoning_effort=low") {
		t.Errorf("fallback argv = %q, want its own model and effort", argv)
	}
}

func TestDryRunOfACallWithNoFallbackShowsNone(t *testing.T) {
	s := newSandbox(t)

	r := s.run("exec", "--dry-run", "--run-id", "d1", "q")

	if _, ok := r.json(t)["fallback"]; ok {
		t.Errorf("a call with no fallback prints a fallback key: %s", r.stdout)
	}
}

func TestRequestRecordsTheChain(t *testing.T) {
	s := newSandbox(t).set("FAKECODEX_FIXTURE", fixture("exec-ok"))

	r := s.run("exec", "--run-id", "r1", "--model", "gpt-a", "--fallback", "provider=codex,model=gpt-b", "q")

	if r.code != 0 {
		t.Fatalf("exit %d stderr %s", r.code, r.stderr)
	}
	req := readJSONFile(t, filepath.Join(s.home, "runs", "r1", "request.json"))
	fallbacks, _ := req["fallback"].([]any)
	if len(fallbacks) != 1 || fallbacks[0].(map[string]any)["model"] != "gpt-b" {
		t.Errorf("request.json fallback = %v", req["fallback"])
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}
