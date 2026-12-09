package cli

import (
	"fmt"
	"strconv"
	"time"

	"github.com/JustAzul/cc-msgate/internal/provider"
	"github.com/JustAzul/cc-msgate/internal/runner"
	"github.com/JustAzul/cc-msgate/internal/store"
	"github.com/JustAzul/cc-msgate/internal/telemetry"
)

// buildJob assembles the runner job of an admitted run from its resolved
// request. Foreground runs and background workers build it the same way, so
// a job behaves exactly like a foreground run.
func buildJob(ctx *Context, st *store.Store, prov provider.Provider, req requestRecord, state store.State, prompt []byte) runner.Job {
	var timeout time.Duration
	if req.TimeoutS != nil {
		timeout = time.Duration(*req.TimeoutS) * time.Second
	}
	warn := func(msg string) { ctx.Warnf("%s", msg) }
	job := runner.Job{
		Store: st, Provider: prov, Plan: req.Plan, Prompt: jobPrompt(prov, req.Relay, prompt), Env: ctx.Env, State: state,
		CleanSentinel: req.CleanSentinel, MaterialLabel: req.MaterialLabel,
		Timeout:  timeout,
		Shutdown: runner.ShutdownFromEnv(ctx.Getenv),
		Warn:     warn, Now: ctx.Now,
		Record:    telemetryRecord(req, state.Background),
		OnFailure: markOnFailure(st, ctx.Now, warn),
	}
	if len(req.Fallback) > 0 {
		job.Fallbacks = candidatesOf(req.Fallback, warn)
		job.Unavailable = heldUnavailable(st, ctx.Now, warn)
		job.WaitDivisor = testWaitDivisor(ctx.Getenv)
	}
	return job
}

// candidatesOf is the runner's view of the fallbacks a request records. A
// provider this build does not know is left out, with a warning.
func candidatesOf(plans []fallbackPlan, warn func(string)) []runner.Candidate {
	var out []runner.Candidate
	for _, fp := range plans {
		prov, ok := provider.Get(fp.Provider)
		if !ok {
			warn(fmt.Sprintf("fallback provider %q is not known to this msgate; it is left out", fp.Provider))
			continue
		}
		out = append(out, runner.Candidate{Provider: prov, Plan: fp.Plan, Model: textOf(fp.Model), Effort: textOf(fp.Effort), Missing: fp.Missing})
	}
	return out
}

// testWaitDivisor is the test-only MSGATE_TEST_RETRY_WAIT_DIVISOR: a whole
// number above 1 that cuts every wait between attempts by that much.
func testWaitDivisor(getenv func(string) string) int {
	n, err := strconv.Atoi(getenv("MSGATE_TEST_RETRY_WAIT_DIVISOR"))
	if err != nil || n <= 1 {
		return 0
	}
	return n
}

func textOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// telemetryRecord holds the run-record fields known once a run is admitted.
func telemetryRecord(req requestRecord, background bool) telemetry.Record {
	return telemetry.Record{
		Provider: req.Provider, Command: req.Command, Purpose: req.Purpose,
		Model: req.Model, ModelSource: req.ModelSource,
		Effort: req.Effort, EffortSource: req.EffortSource,
		Sandbox: req.Sandbox, Source: req.Source, SessionID: nullable(req.SessionID),
		TimeoutS: req.TimeoutS, Cwd: req.Cwd, Background: background, Attrs: req.Attrs,
	}
}

// envMillis reads a test-only duration override: positive whole milliseconds;
// anything else is ignored.
func envMillis(getenv func(string) string, key string) (time.Duration, bool) {
	n, err := strconv.Atoi(getenv(key))
	if err != nil || n <= 0 {
		return 0, false
	}
	return time.Duration(n) * time.Millisecond, true
}
