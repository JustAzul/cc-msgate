// Package claude adapts the Claude Code CLI run headless as `claude -p`: plan
// building and event parsing.
package claude

import (
	"fmt"
	"strings"

	"github.com/JustAzul/cc-msgate/internal/provider"
)

func init() { provider.Register(New()) }

type adapter struct{}

// New returns the Claude adapter.
func New() provider.Provider { return adapter{} }

func (adapter) Name() string { return "claude" }

// Capabilities has no resume: a turn keeps no session, so there is nothing to
// resume.
func (adapter) Capabilities() provider.Capabilities {
	return provider.Capabilities{
		Commands:      []string{"exec", "review"},
		ReviewTargets: []string{"base", "uncommitted", "commit"},
		Sandboxes:     []string{"read-only", "workspace-write"},
		ReportsUsage:  true,
		Harnesses:     []string{provider.HarnessFull},
	}
}

// reservedFlags are the tokens the adapter sets itself or that would change what
// a turn may do or keep.
var reservedFlags = map[string]bool{
	"-p": true, "--print": true, "--model": true, "--effort": true,
	"--output-format": true, "--input-format": true, "--verbose": true,
	"--settings": true, "--setting-sources": true,
	"--strict-mcp-config": true, "--mcp-config": true,
	"--no-session-persistence": true,
	"--permission-mode":        true, "--permission-prompt-tool": true,
	"--dangerously-skip-permissions": true, "--allow-dangerously-skip-permissions": true,
	"--allowedTools": true, "--allowed-tools": true,
	"--disallowedTools": true, "--disallowed-tools": true,
	"--tools": true, "--add-dir": true,
	"-c": true, "--continue": true, "-r": true, "--resume": true,
	"--session-id": true, "--fork-session": true,
}

// ReservedFlag reports whether a native passthrough token is one the SDK owns.
// The CLI passes each token alone and each token joined by a space to its
// successor, so a "--model x" pair arrives as one string; a long flag is
// matched by its name before any "=" or space.
func (adapter) ReservedFlag(arg string) bool {
	name := arg
	if strings.HasPrefix(arg, "--") {
		if i := strings.IndexAny(arg, "= "); i >= 0 {
			name = arg[:i]
		}
	}
	return reservedFlags[name]
}

func (adapter) VersionArgs() []string { return []string{"--version"} }

// readOnlyRules are the tools a turn may use without asking: the file readers
// and the git commands that only read. Each Bash rule keeps a space before its
// `*`: without it the rule is a bare prefix, and `git diff*` also admits
// `git difftool`, which runs any command through -x/--extcmd.
var readOnlyRules = []string{
	"Read", "Grep", "Glob",
	"Bash(git diff)", "Bash(git diff *)",
	"Bash(git log)", "Bash(git log *)",
	"Bash(git show)", "Bash(git show *)",
	"Bash(git status)", "Bash(git status *)",
	"Bash(git --literal-pathspecs diff *)",
	"Bash(git ls-files)", "Bash(git ls-files *)",
}

// deniedRules are refused even where an allow rule matches: the GitHub CLI,
// difftool, and the git options that write a file or run an external diff
// program.
var deniedRules = []string{
	"Bash(gh *)",
	"Bash(git difftool*)",
	"Bash(* --output*)",
	"Bash(* --ext-diff*)",
}

func (adapter) BuildPlan(req provider.Request) (provider.Plan, error) {
	if req.Harness != "" && req.Harness != provider.HarnessFull {
		return provider.Plan{}, fmt.Errorf("claude: does not support harness level %q", req.Harness)
	}
	stdin, text, err := stdinFor(req)
	if err != nil {
		return provider.Plan{}, err
	}
	sandbox, err := sandboxFlags(req.Sandbox)
	if err != nil {
		return provider.Plan{}, err
	}
	argv := []string{"claude", "-p", "--output-format", "stream-json", "--verbose"}
	if req.Model != "" {
		argv = append(argv, "--model", req.Model)
	}
	if req.Effort != "" {
		argv = append(argv, "--effort", req.Effort)
	}
	// Only the user's own settings load: a project's settings in the reviewed
	// tree could otherwise add rules that let the turn do more than its sandbox.
	argv = append(argv, "--settings", `{"disableAllHooks": true}`, "--setting-sources", "user",
		"--strict-mcp-config", "--no-session-persistence")
	argv = append(argv, sandbox...)
	argv = append(argv, req.Passthrough...)
	return provider.Plan{
		Argv:             argv,
		Stdin:            stdin,
		Dir:              req.Cwd,
		EnvAdd:           map[string]string{"AGENT_REVIEW_FALLBACK_CHILD": "1", "AUTO_REFLECTION_LOCK": "1"},
		EnvRemove:        []string{},
		StdinText:        text,
		OutputFromStream: true,
	}, nil
}

// stdinFor is what the provider receives on standard input: the prompt never
// goes in argv, because --allowedTools is variadic and would swallow a
// positional one.
func stdinFor(req provider.Request) (provider.StdinSource, string, error) {
	switch req.Command {
	case "exec":
		return provider.StdinPrompt, "", nil
	case "review":
		text, err := reviewPrompt(req.ReviewTarget, req.ReviewRef)
		if err != nil {
			return "", "", err
		}
		return provider.StdinPlan, text, nil
	}
	return "", "", fmt.Errorf("claude: unknown command %q", req.Command)
}

// sandboxFlags are the flags that bound what a turn may do. --allowedTools and
// --disallowedTools are variadic, so the permission mode, a flag, ends the list
// and nothing positional can be read into them.
func sandboxFlags(sandbox string) ([]string, error) {
	var tools, mode string
	switch sandbox {
	case "", "read-only":
		tools, mode = "Read,Grep,Glob,Bash", "dontAsk"
	case "workspace-write":
		// acceptEdits accepts file edits inside the working directory only.
		tools, mode = "Read,Grep,Glob,Edit,Write,Bash", "acceptEdits"
	default:
		return nil, fmt.Errorf("claude: unknown sandbox mode %q", sandbox)
	}
	flags := []string{"--tools", tools, "--allowedTools"}
	flags = append(flags, readOnlyRules...)
	flags = append(flags, "--disallowedTools")
	flags = append(flags, deniedRules...)
	return append(flags, "--permission-mode", mode), nil
}
