package claude_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/JustAzul/cc-msgate/internal/provider"
	"github.com/JustAzul/cc-msgate/internal/provider/claude"
)

var readOnlyRules = []string{
	"Read", "Grep", "Glob",
	"Bash(git diff)", "Bash(git diff *)",
	"Bash(git log)", "Bash(git log *)",
	"Bash(git show)", "Bash(git show *)",
	"Bash(git status)", "Bash(git status *)",
	"Bash(git --literal-pathspecs diff *)",
	"Bash(git ls-files)", "Bash(git ls-files *)",
}

var deniedRules = []string{"Bash(gh *)", "Bash(git difftool*)", "Bash(* --output*)", "Bash(* --ext-diff*)"}

// wantArgv is the argv of a turn with the given model, effort, tools, permission
// mode and passthrough.
func wantArgv(model, effort, tools, mode string, passthrough ...string) []string {
	argv := []string{"claude", "-p", "--output-format", "stream-json", "--verbose"}
	if model != "" {
		argv = append(argv, "--model", model)
	}
	if effort != "" {
		argv = append(argv, "--effort", effort)
	}
	argv = append(argv, "--settings", `{"disableAllHooks": true}`, "--setting-sources", "user",
		"--strict-mcp-config", "--no-session-persistence", "--tools", tools, "--allowedTools")
	argv = append(argv, readOnlyRules...)
	argv = append(argv, "--disallowedTools")
	argv = append(argv, deniedRules...)
	argv = append(argv, "--permission-mode", mode)
	return append(argv, passthrough...)
}

func TestBuildPlanExecReadOnly(t *testing.T) {
	cwd := t.TempDir()
	for _, sandbox := range []string{"read-only", ""} {
		plan, err := claude.New().BuildPlan(provider.Request{
			Command: "exec", Cwd: cwd, Model: "m", Effort: "high", Sandbox: sandbox,
			Passthrough: []string{"--max-turns", "3"},
		})
		if err != nil {
			t.Fatalf("sandbox %q: %v", sandbox, err)
		}

		want := wantArgv("m", "high", "Read,Grep,Glob,Bash", "dontAsk", "--max-turns", "3")
		if !reflect.DeepEqual(plan.Argv, want) {
			t.Errorf("sandbox %q argv\n got %q\nwant %q", sandbox, plan.Argv, want)
		}
		if plan.Stdin != provider.StdinPrompt || plan.StdinText != "" || plan.Dir != cwd || !plan.OutputFromStream {
			t.Errorf("sandbox %q: stdin=%q text=%q dir=%q fromStream=%v", sandbox, plan.Stdin, plan.StdinText, plan.Dir, plan.OutputFromStream)
		}
		assertGuardEnv(t, plan)
	}
}

// assertGuardEnv fails the test unless the plan adds the two guard variables
// and removes nothing, with the removal list present rather than nil.
func assertGuardEnv(t *testing.T, plan provider.Plan) {
	t.Helper()
	wantEnv := map[string]string{"AGENT_REVIEW_FALLBACK_CHILD": "1", "AUTO_REFLECTION_LOCK": "1"}
	if !reflect.DeepEqual(plan.EnvAdd, wantEnv) || plan.EnvRemove == nil || len(plan.EnvRemove) != 0 {
		t.Errorf("env add %v remove %#v", plan.EnvAdd, plan.EnvRemove)
	}
}

func TestBuildPlanWorkspaceWrite(t *testing.T) {
	plan, err := claude.New().BuildPlan(provider.Request{Command: "exec", Cwd: t.TempDir(), Sandbox: "workspace-write"})
	if err != nil {
		t.Fatal(err)
	}

	want := wantArgv("", "", "Read,Grep,Glob,Edit,Write,Bash", "acceptEdits")
	if !reflect.DeepEqual(plan.Argv, want) {
		t.Errorf("argv\n got %q\nwant %q", plan.Argv, want)
	}
}

func TestBuildPlanAFlagFollowsEveryVariadicFlag(t *testing.T) {
	plan, err := claude.New().BuildPlan(provider.Request{Command: "exec", Cwd: t.TempDir(), Passthrough: []string{"--x"}})
	if err != nil {
		t.Fatal(err)
	}

	for _, flag := range []string{"--allowedTools", "--disallowedTools"} {
		i := slices.Index(plan.Argv, flag)
		if i < 0 {
			t.Fatalf("%s missing from %q", flag, plan.Argv)
		}
		j := i + 1
		for j < len(plan.Argv) && !strings.HasPrefix(plan.Argv[j], "--") {
			j++
		}
		if j == len(plan.Argv) {
			t.Errorf("no flag follows the values of %s: %q", flag, plan.Argv)
		}
	}
}

func TestBuildPlanKeepsThePromptOutOfArgv(t *testing.T) {
	plan, err := claude.New().BuildPlan(provider.Request{Command: "review", Cwd: t.TempDir(), ReviewTarget: "uncommitted"})
	if err != nil {
		t.Fatal(err)
	}

	if plan.Stdin != provider.StdinPlan || plan.StdinText == "" {
		t.Fatalf("stdin=%q text=%q, want a plan stdin with text", plan.Stdin, plan.StdinText)
	}
	for _, arg := range plan.Argv {
		if strings.Contains(arg, "Review ") {
			t.Errorf("argv carries the prompt: %q", arg)
		}
	}
}

func TestBuildPlanReviewPrompts(t *testing.T) {
	cases := []struct {
		target, ref string
		contains    []string
	}{
		{"uncommitted", "", []string{"git status", "git diff HEAD", "untracked"}},
		{"base", "main", []string{"git diff main...HEAD"}},
		{"commit", "abc123", []string{"git show abc123"}},
	}
	for _, c := range cases {
		plan, err := claude.New().BuildPlan(provider.Request{
			Command: "review", Cwd: t.TempDir(), ReviewTarget: c.target, ReviewRef: c.ref,
		})
		if err != nil {
			t.Fatalf("%s: %v", c.target, err)
		}

		for _, want := range append(c.contains, "severity", "file:line", "no issues") {
			if !strings.Contains(plan.StdinText, want) {
				t.Errorf("%s prompt lacks %q:\n%s", c.target, want, plan.StdinText)
			}
		}
	}
}

func TestBuildPlanRefusesWhatItCannotRun(t *testing.T) {
	cwd := t.TempDir()
	cases := map[string]provider.Request{
		"review without a target":     {Command: "review", Cwd: cwd},
		"review --base without a ref": {Command: "review", Cwd: cwd, ReviewTarget: "base"},
		"review --commit without ref": {Command: "review", Cwd: cwd, ReviewTarget: "commit"},
		"review of an unknown target": {Command: "review", Cwd: cwd, ReviewTarget: "stash", ReviewRef: "x"},
		"resume":                      {Command: "resume", Cwd: cwd, SessionID: "S-1"},
		"an unknown command":          {Command: "chat", Cwd: cwd},
		"a lean harness":              {Command: "exec", Cwd: cwd, Harness: "lean"},
		"an unknown sandbox":          {Command: "exec", Cwd: cwd, Sandbox: "danger-full-access"},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := claude.New().BuildPlan(req); err == nil {
				t.Error("built a plan")
			}
		})
	}
}

func TestBuildPlanAcceptsTheFullHarness(t *testing.T) {
	for _, level := range []string{"", "full"} {
		if _, err := claude.New().BuildPlan(provider.Request{Command: "exec", Cwd: t.TempDir(), Harness: level}); err != nil {
			t.Errorf("harness %q: %v", level, err)
		}
	}
}

func TestCapabilities(t *testing.T) {
	p := claude.New()
	caps := p.Capabilities()

	if p.Name() != "claude" {
		t.Errorf("name = %q", p.Name())
	}
	want := provider.Capabilities{
		Commands:      []string{"exec", "review"},
		ReviewTargets: []string{"base", "uncommitted", "commit"},
		Sandboxes:     []string{"read-only", "workspace-write"},
		ReportsUsage:  true,
		Harnesses:     []string{"full"},
	}
	if !reflect.DeepEqual(caps, want) {
		t.Errorf("capabilities = %+v, want %+v", caps, want)
	}
	if caps.Supports("resume") {
		t.Error("claude supports resume")
	}
	if got, ok := provider.Get("claude"); !ok || got.Name() != "claude" {
		t.Error("claude is not registered")
	}
	if _, ok := p.(provider.ImplicitCaching); ok {
		t.Error("claude declares implicit cache writes, but it reports them")
	}
	if !reflect.DeepEqual(p.VersionArgs(), []string{"--version"}) {
		t.Errorf("version args = %q", p.VersionArgs())
	}
}

func TestReservedFlag(t *testing.T) {
	p := claude.New()
	reserved := []string{
		"-p", "--print", "--model", "--effort", "--output-format", "--input-format", "--verbose",
		"--settings", "--setting-sources", "--strict-mcp-config", "--mcp-config",
		"--no-session-persistence", "--permission-mode", "--permission-prompt-tool",
		"--dangerously-skip-permissions", "--allow-dangerously-skip-permissions",
		"--allowedTools", "--allowed-tools", "--disallowedTools", "--disallowed-tools",
		"--tools", "--add-dir", "-c", "--continue", "-r", "--resume", "--session-id", "--fork-session",
		"--model=opus", "--permission-mode=plan", "--settings={}", "--add-dir=/x",
		"--model opus", "--tools Bash",
	}
	for _, arg := range reserved {
		if !p.ReservedFlag(arg) {
			t.Errorf("%q is not reserved", arg)
		}
	}
	for _, arg := range []string{"--max-turns", "--max-turns=3", "--append-system-prompt", "-d", "--debug", "3", "", "--modelx"} {
		if p.ReservedFlag(arg) {
			t.Errorf("%q is reserved", arg)
		}
	}
}

// parseFixture feeds each line of a fixture under testdata/claude to ParseEvent.
func parseFixture(t *testing.T, name string) []provider.Event {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../../testdata/claude", name))
	if err != nil {
		t.Fatal(err)
	}
	var events []provider.Event
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		ev, ok := claude.New().ParseEvent([]byte(line))
		if !ok {
			t.Fatalf("line unparseable: %s", line)
		}
		events = append(events, ev)
	}
	return events
}

func TestParseEventOfARecordedRun(t *testing.T) {
	events := parseFixture(t, "exec-ok.jsonl")

	var progress []provider.Progress
	for _, ev := range events {
		if ev.Progress != nil {
			progress = append(progress, *ev.Progress)
		}
	}
	wantProgress := []provider.Progress{
		{Kind: "reasoning", Text: "Look at the diff first."},
		{Kind: "command", Text: "git diff HEAD"},
		{Kind: "command", Text: "Read /work/repo/a.go"},
		{Kind: "message", Text: "No issues found."},
	}
	if !reflect.DeepEqual(progress, wantProgress) {
		t.Errorf("progress\n got %+v\nwant %+v", progress, wantProgress)
	}
	for _, ev := range events {
		if ev.SessionID != "" {
			t.Errorf("an event reports session %q: a turn keeps no session, so none may be recorded", ev.SessionID)
		}
	}
	last := events[len(events)-1]
	wantUsage := &provider.Usage{InputTokens: 577, CachedInputTokens: 445, CacheWriteInputTokens: 120, OutputTokens: 73}
	if last.Output != "No issues found." || last.ErrorMsg != "" || !reflect.DeepEqual(last.Usage, wantUsage) {
		t.Errorf("result event = %+v, usage %+v, want output and usage %+v", last, last.Usage, wantUsage)
	}
}

func TestParseEventOfAFailedRun(t *testing.T) {
	cases := []struct {
		fixture, errMsg string
		usage           provider.Usage
	}{
		{"error-rate-limit.jsonl", "You've hit your limit \u00b7 resets 3pm (America/Recife)", provider.Usage{}},
		{"error-max-turns.jsonl", "first failure; second failure", provider.Usage{InputTokens: 5, OutputTokens: 2}},
	}
	for _, c := range cases {
		events := parseFixture(t, c.fixture)

		last := events[len(events)-1]
		if last.ErrorMsg != c.errMsg || !last.Failed || last.Output != "" || last.Usage == nil || *last.Usage != c.usage {
			t.Errorf("%s: event = %+v, usage %+v, want error %q, usage %+v", c.fixture, last, last.Usage, c.errMsg, c.usage)
		}
	}
}

func TestParseEventLines(t *testing.T) {
	cases := []struct {
		name, line string
		want       provider.Event
	}{
		{"init", `{"type":"system","subtype":"init","session_id":"S-1","model":"m"}`, provider.Event{}},
		{"another system event", `{"type":"system","subtype":"hook_started","session_id":"S-1"}`, provider.Event{}},
		{"text", `{"type":"assistant","message":{"content":[{"type":"text","text":"hi"}]}}`,
			provider.Event{Progress: &provider.Progress{Kind: "message", Text: "hi"}}},
		{"the last block wins", `{"type":"assistant","message":{"content":[{"type":"text","text":"first"},{"type":"tool_use","name":"Grep","input":{"pattern":"foo","path":"/x"}}]}}`,
			provider.Event{Progress: &provider.Progress{Kind: "command", Text: "Grep foo"}}},
		{"file path first", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/a","path":"/b"}}]}}`,
			provider.Event{Progress: &provider.Progress{Kind: "command", Text: "Read /a"}}},
		{"path last", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Glob","input":{"path":"/b"}}]}}`,
			provider.Event{Progress: &provider.Progress{Kind: "command", Text: "Glob /b"}}},
		{"a tool with no target", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"TodoWrite","input":{}}]}}`,
			provider.Event{Progress: &provider.Progress{Kind: "command", Text: "TodoWrite"}}},
		{"an empty text falls back to the block before", `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":""}]}}`,
			provider.Event{Progress: &provider.Progress{Kind: "reasoning", Text: "hm"}}},
		{"no content", `{"type":"assistant","message":{"content":[]}}`, provider.Event{}},
		{"a tool result", `{"type":"user","message":{"content":[{"type":"tool_result"}]}}`, provider.Event{}},
		{"success without usage", `{"type":"result","subtype":"success","is_error":false,"result":"done"}`, provider.Event{Output: "done"}},
		{"error subtype with the result text", `{"type":"result","subtype":"error_max_turns","is_error":false,"result":"too long"}`,
			provider.Event{ErrorMsg: "too long", Failed: true}},
		{"error subtype alone", `{"type":"result","subtype":"error_max_turns"}`, provider.Event{ErrorMsg: "error_max_turns", Failed: true}},
		{"is_error with the errors array", `{"type":"result","subtype":"success","is_error":true,"errors":["a","b"]}`,
			provider.Event{ErrorMsg: "a; b", Failed: true}},
		{"an unknown type", `{"type":"rate_limit_event"}`, provider.Event{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := claude.New().ParseEvent([]byte(c.line))

			if !ok || !reflect.DeepEqual(got, c.want) {
				t.Errorf("event = %+v (ok %v), want %+v", got, ok, c.want)
			}
		})
	}
}

func TestParseEventRejectsWhatIsNotJSON(t *testing.T) {
	for _, line := range []string{"", "not json", `{"type":`} {
		if got, ok := claude.New().ParseEvent([]byte(line)); ok || !reflect.DeepEqual(got, provider.Event{}) {
			t.Errorf("%q: event = %+v ok = %v, want empty and false", line, got, ok)
		}
	}
}

// recording is what the fake claude wrote about one run.
type recording struct {
	Argv  []string          `json:"argv"`
	Stdin string            `json:"stdin"`
	Cwd   string            `json:"cwd"`
	Env   map[string]string `json:"env"`
}

// runPlan runs the plan against the fake Claude, which prints the fixture, and
// returns what the fake recorded about the run and what it printed.
func runPlan(t *testing.T, plan provider.Plan, fixture string) (recording, []byte) {
	t.Helper()
	record := filepath.Join(t.TempDir(), "record.json")
	path, err := filepath.Abs(filepath.Join("../../../testdata/claude", fixture))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(fakeBinDir, plan.Argv[0]), plan.Argv[1:]...)
	cmd.Dir = plan.Dir
	cmd.Stdin = strings.NewReader(plan.StdinText)
	cmd.Env = append(os.Environ(), "FAKECLAUDE_RECORD="+record, "FAKECLAUDE_FIXTURE="+path)
	for k, v := range plan.EnvAdd {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	var got recording
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	return got, out
}

// finalOutput is the Output of the last event of stream that carries one.
func finalOutput(t *testing.T, stream []byte) string {
	t.Helper()
	var output string
	for _, line := range strings.Split(strings.TrimSpace(string(stream)), "\n") {
		ev, ok := claude.New().ParseEvent([]byte(line))
		if !ok {
			t.Fatalf("unparseable: %s", line)
		}
		if ev.Output != "" {
			output = ev.Output
		}
	}
	return output
}

func TestAPlanRunsAgainstTheFakeClaude(t *testing.T) {
	plan, err := claude.New().BuildPlan(provider.Request{
		Command: "review", Cwd: t.TempDir(), Model: "m", ReviewTarget: "commit", ReviewRef: "abc123",
	})
	if err != nil {
		t.Fatal(err)
	}

	got, out := runPlan(t, plan, "exec-ok.jsonl")

	if got.Stdin != plan.StdinText || got.Env["AGENT_REVIEW_FALLBACK_CHILD"] != "1" || !slices.Equal(got.Argv[1:], plan.Argv[1:]) {
		t.Errorf("recording = %+v, want the plan's stdin, argv and env", got)
	}
	if output := finalOutput(t, out); output != "No issues found." {
		t.Errorf("output = %q, want the fixture's answer", output)
	}
}

func TestFakeClaudeReportsItsVersionAndAnUnreadableFixture(t *testing.T) {
	bin := filepath.Join(fakeBinDir, "claude")
	version := exec.Command(bin, "--version")
	version.Env = append(os.Environ(), "FAKECLAUDE_VERSION=9.9.9")
	out, err := version.Output()
	if err != nil || strings.TrimSpace(string(out)) != "9.9.9" {
		t.Errorf("--version = %q, %v", out, err)
	}

	failing := exec.Command(bin, "-p")
	failing.Env = append(os.Environ(), "FAKECLAUDE_EXIT=3", "FAKECLAUDE_FIXTURE=/nonexistent")
	err = failing.Run()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 99 {
		t.Errorf("an unreadable fixture: err = %v, want exit 99", err)
	}

	exiting := exec.Command(bin, "-p")
	exiting.Env = append(os.Environ(), "FAKECLAUDE_EXIT=3")
	err = exiting.Run()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 3 {
		t.Errorf("FAKECLAUDE_EXIT=3: err = %v, want exit 3", err)
	}
}
