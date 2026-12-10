package runner

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/JustAzul/cc-msgate/internal/provider"
	"github.com/JustAzul/cc-msgate/internal/store"
)

// Candidate is a provider a call accepts after its primary, with the plan and
// the settings it runs with.
type Candidate struct {
	Provider provider.Provider
	Plan     provider.Plan
	Model    string
	Effort   string
	// Missing says why the candidate's plan could not be built, such as a
	// binary that is not installed; such a candidate is skipped.
	Missing string
}

// SDK status and exit of a call none of whose candidates could be tried.
const (
	SDKStatusUnavailable = "unavailable"
	ExitUnavailable      = 69
)

// runCandidates runs the call: its one plan when it names no fallback, else
// each candidate in turn under the policy decide applies.
func (j *Job) runCandidates(st *store.State, sigs <-chan os.Signal) (outcome, error) {
	if len(j.Fallbacks) == 0 {
		return j.attempt(st, sigs)
	}

	chain := append([]Candidate{j.primary()}, j.Fallbacks...)
	var last *outcome
	for i, c := range chain {
		if why := j.skipReason(c); why != "" {
			j.addAttempt(st, skipped(c, why))
			continue
		}
		j.use(st, c, i > 0)
		o, done, err := j.runCandidate(st, c, i == len(chain)-1, sigs)
		if err != nil || done {
			return o, err
		}
		last = &o
	}
	return j.exhausted(st, last), nil
}

// primary is the call's first candidate: the job's own plan and the settings
// it was admitted with.
func (j *Job) primary() Candidate {
	return Candidate{Provider: j.Provider, Plan: j.Plan, Model: deref(j.Record.Model), Effort: deref(j.Record.Effort)}
}

// skipReason is why a candidate is passed over without an attempt, or "".
func (j *Job) skipReason(c Candidate) string {
	if c.Missing != "" {
		return c.Missing
	}
	if j.Unavailable == nil {
		return ""
	}
	return j.Unavailable(c.Provider.Name())
}

// use makes c the job's provider and plan. A candidate after the primary also
// takes over the conversation, so its session is recorded under its provider
// and a later turn runs with its settings.
func (j *Job) use(st *store.State, c Candidate, takesOver bool) {
	j.Provider, j.Plan = c.Provider, c.Plan
	st.Provider = c.Provider.Name()
	if takesOver {
		j.moveConversation(st, c)
	}
	j.writeState(st)
}

// runCandidate makes the attempts of one candidate. done is true when the call
// ends with the outcome; false sends it to the next candidate.
func (j *Job) runCandidate(st *store.State, c Candidate, last bool, sigs <-chan os.Signal) (outcome, bool, error) {
	for n := 1; ; n++ {
		started := j.Now()
		j.clearOutput(st.OutputPath)
		o, err := j.attempt(st, sigs)
		if err != nil {
			return o, true, err
		}

		end := j.endOf(o, c.Provider)
		next, asked := j.nextStep(end, n, last)
		j.addAttempt(st, tried(c, n, started, j.Now().Sub(started), o, end, next))
		j.markIfUnusable(c, o)

		switch {
		case asked:
			return j.cancelledBy(j.stopSignalOr(syscall.SIGTERM)), true, nil
		case next.action == actionFallback:
			return o, false, nil
		case next.action == actionRetry:
			if cancelled, stopped := j.pause(next.wait, sigs); stopped {
				return cancelled, true, nil
			}
		default:
			return j.withChainExcerpt(st, o), true, nil
		}
	}
}

// nextStep is the policy's step after an attempt, turned into a stop when the
// call was asked to stop and the policy would go on; asked reports that case.
func (j *Job) nextStep(end attemptEnd, n int, last bool) (next step, asked bool) {
	next = decide(end, n, last, j.waits(), j.timeLeft())
	goesOn := next.action == actionRetry || next.action == actionFallback
	if goesOn && j.stopRequested() {
		return step{action: actionStop, note: "the call was asked to stop"}, true
	}
	return next, false
}

// endOf is how an attempt ended, as the policy reads it.
func (j *Job) endOf(o outcome, prov provider.Provider) attemptEnd {
	e := attemptEnd{
		ok:        o.state == "" && o.exitCode == 0,
		timedOut:  o.state == "timeout",
		signalled: o.state == "cancelled",
		missing:   o.sdkStatus == SDKStatusProviderMissing,
	}
	if !e.ok {
		e.class = provider.ClassifyFailure(prov, excerptOf(o))
	}
	return e
}

// markIfUnusable tells the health cache about an attempt that failed because
// its provider cannot be used now.
func (j *Job) markIfUnusable(c Candidate, o outcome) {
	if j.OnFailure != nil && (o.state == "" && o.exitCode != 0) {
		j.OnFailure(c.Provider, excerptOf(o))
	}
}

// pause waits d, cut by the test-only divisor, before the next attempt. A
// signal ends the wait and the call, cancelled.
func (j *Job) pause(d time.Duration, sigs <-chan os.Signal) (outcome, bool) {
	if j.WaitDivisor > 1 {
		d /= time.Duration(j.WaitDivisor)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return outcome{}, false
	case sig := <-sigs:
		s, _ := sig.(syscall.Signal)
		return j.cancelledBy(s), true
	}
}

// cancelledBy is the outcome of a call a signal ended between attempts.
func (j *Job) cancelledBy(sig syscall.Signal) outcome {
	code := 128 + int(sig)
	if j.Store.CancelRequested(j.State.RunID) {
		code = 130
	}
	return outcome{state: "cancelled", label: "cancelled", exitCode: code, sdkStatus: SDKStatusCancelled, excerpt: "cancelled by " + signalName(sig)}
}

// stopRequested reports whether the call was asked to stop while an attempt
// was ending, which the attempt's own result may have hidden.
func (j *Job) stopRequested() bool {
	return j.stopSignal != 0 || j.Store.CancelRequested(j.State.RunID)
}

// stopSignalOr is the signal that asked the call to stop, or def when a cancel
// request is all there is.
func (j *Job) stopSignalOr(def syscall.Signal) syscall.Signal {
	if j.stopSignal != 0 {
		return j.stopSignal
	}
	return def
}

func (j *Job) waits() []time.Duration {
	if j.Waits != nil {
		return j.Waits
	}
	return DefaultWaits
}

// timeLeft is the time to the call's deadline, 0 when it has none and a
// sliver once it has passed, so no wait fits.
func (j *Job) timeLeft() time.Duration {
	if j.deadline.IsZero() {
		return 0
	}
	return max(time.Until(j.deadline), time.Nanosecond)
}

// clearOutput removes what an earlier attempt wrote, so the outcome reads the
// attempt that ends the call.
func (j *Job) clearOutput(path string) {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		j.Warn(fmt.Sprintf("could not clear the output of an earlier attempt: %v", err))
	}
}

// exhausted is the outcome of a chain that ran out of candidates: the last
// attempt's, or when none was made, a failure that never started a provider.
func (j *Job) exhausted(st *store.State, last *outcome) outcome {
	if last == nil {
		return outcome{state: "failed", label: "error", exitCode: ExitUnavailable, sdkStatus: SDKStatusUnavailable, excerpt: chainSummary(st.Attempts, "")}
	}
	return j.withChainExcerpt(st, *last)
}

// withChainExcerpt names, for a call that failed on a provider's exit, every
// candidate tried and why, ahead of the last attempt's own excerpt.
func (j *Job) withChainExcerpt(st *store.State, o outcome) outcome {
	if o.state != "" || o.exitCode == 0 {
		return o
	}
	o.excerpt = chainSummary(st.Attempts, excerptOf(o))
	return o
}

// chainSummary is "<candidate>: <why>; ..." for the attempt that ended each
// candidate, then the last error text, cut to the excerpt's length.
func chainSummary(attempts []store.Attempt, lastError string) string {
	var parts []string
	for _, a := range attempts {
		if a.Action == actionRetry {
			continue
		}
		parts = append(parts, CandidateLabel(a.Provider, deref(a.Model))+": "+attemptWhy(a))
	}
	text := strings.Join(parts, "; ")
	if lastError != "" {
		text += " — " + lastError
	}
	if r := []rune(text); len(r) > excerptMaxRunes {
		text = string(r[:excerptMaxRunes])
	}
	return text
}

func attemptWhy(a store.Attempt) string {
	why := a.Class
	if a.Action == actionSkip {
		why = "skipped, " + a.Note
	}
	if a.Attempt > 1 {
		why += fmt.Sprintf(" after %d attempts", a.Attempt)
	}
	if a.Action == actionStop && a.Note != "" {
		why += " (" + a.Note + ")"
	}
	return why
}

// CandidateLabel names a candidate as "<provider>/<model>", or the provider
// alone when the candidate leaves the model to it.
func CandidateLabel(name, model string) string {
	if model == "" {
		return name
	}
	return name + "/" + model
}

// FallbackReason says why a call left its primary: the first candidate it
// fell over from or skipped, and why; "" when it never left it.
func FallbackReason(attempts []store.Attempt) string {
	for _, a := range attempts {
		if a.Action == actionFallback || a.Action == actionSkip {
			return CandidateLabel(a.Provider, deref(a.Model)) + ": " + attemptWhy(a)
		}
	}
	return ""
}

// excerptOf is the error text of an attempt's outcome.
func excerptOf(o outcome) string {
	if o.excerpt != "" {
		return o.excerpt
	}
	return errorExcerpt(o.eventError, o.exitCode, o.stderrLine)
}

// addAttempt records one more attempt in the run's state, so a reader sees it
// while the call goes on.
func (j *Job) addAttempt(st *store.State, a store.Attempt) {
	st.Attempts = append(st.Attempts, a)
	st.ProviderPGID, st.ProviderStartTime = 0, nil // no provider runs between attempts
	j.writeState(st)
}

func (j *Job) writeState(st *store.State) {
	if err := j.Store.WriteState(st.RunID, *st); err != nil {
		j.Warn(fmt.Sprintf("could not write the run's state: %v", err))
	}
}

// moveConversation hands the conversation of this run's first turn to c: its
// provider, its settings, and no session yet.
func (j *Job) moveConversation(st *store.State, c Candidate) {
	err := j.Store.UpdateConversation(st.ConversationID, func(conv *store.Conversation) {
		if conv.ActiveRunID == nil || *conv.ActiveRunID != st.RunID {
			return
		}
		conv.Provider = c.Provider.Name()
		conv.ProviderSessionID = nil
		conv.Defaults.Model, conv.Defaults.Effort = c.Model, c.Effort
		conv.UpdatedAt = j.stamp()
	})
	if err != nil {
		j.Warn(fmt.Sprintf("could not move the conversation to provider %s: %v", c.Provider.Name(), err))
	}
}

func skipped(c Candidate, why string) store.Attempt {
	return store.Attempt{
		Provider: c.Provider.Name(), Model: nullable(c.Model), Effort: nullable(c.Effort),
		Class: "unavailable", Action: actionSkip, Note: why,
	}
}

func tried(c Candidate, n int, started time.Time, took time.Duration, o outcome, e attemptEnd, next step) store.Attempt {
	at := started.UTC().Format(time.RFC3339)
	a := store.Attempt{
		Provider: c.Provider.Name(), Model: nullable(c.Model), Effort: nullable(c.Effort),
		Attempt: n, StartedAt: &at, DurationMS: took.Milliseconds(), ExitCode: o.providerExit,
		Class: classOf(e), Action: next.action, Note: next.note,
	}
	if !e.ok {
		a.Excerpt = nullable(excerptOf(o))
	}
	if next.action == actionRetry {
		s := int64(next.wait / time.Second)
		a.WaitS = &s
	}
	return a
}

// classOf names how an attempt ended for its record.
func classOf(e attemptEnd) string {
	switch {
	case e.ok:
		return ""
	case e.timedOut:
		return "timeout"
	case e.signalled:
		return "cancelled"
	case e.missing:
		return "missing"
	}
	return string(e.class)
}
