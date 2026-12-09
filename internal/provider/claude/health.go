package claude

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/JustAzul/cc-msgate/internal/provider"
	"github.com/JustAzul/cc-msgate/internal/statuspage"
)

// StatusURLEnv names the environment variable that points the status page check
// at another source, or switches it off with "off".
const StatusURLEnv = "MSGATE_STATUS_URL_ANTHROPIC"

// DefaultStatusURL is Anthropic's status page.
const DefaultStatusURL = "https://status.claude.com/api/v2/summary.json"

// StatusComponents are the status page components whose major outage stops
// Claude.
var StatusComponents = []string{"Claude API (api.anthropic.com)", "Claude Code"}

// statusPageTimeout is how long the status page may take before the check
// counts as unable to run.
const statusPageTimeout = 5 * time.Second

// CheckStatusPage is Claude's health from Anthropic's status page: a major
// outage of a watched component marks it down. A page that cannot be read, or
// is switched off, says nothing, and with nothing to go on the reason is
// unknown. The adapter declares no health check of its own: Claude's account is
// one, so the provider cache keeps it under a single key, anthropic, checked by
// this page, and the claude provider is held back by what that key holds.
func CheckStatusPage(ctx context.Context, env []string) provider.Health {
	health := provider.Health{CheckedAt: time.Now().UTC()}
	url := lookupEnv(env, StatusURLEnv)
	if url == "" {
		url = DefaultStatusURL
	}
	timed, cancel := context.WithTimeout(ctx, statusPageTimeout)
	defer cancel()
	down, err := statuspage.MajorOutage(timed, url, StatusComponents...)
	switch {
	case err == nil && down:
		health.Reason = provider.ReasonProviderOutage
	case err == nil:
		health.Available = true
	default:
		health.Available, health.Reason = true, provider.ReasonUnknown
		if why := statusSkipReason(timed, err); why != "" {
			health.Skipped = []string{"status page: " + why}
		}
	}
	return health
}

// statusSkipReason says briefly why the status page could not be read; it is
// empty for a page switched off on purpose.
func statusSkipReason(timed context.Context, err error) string {
	switch {
	case errors.Is(err, statuspage.ErrOff):
		return ""
	case timed.Err() != nil:
		return "timed out"
	case errors.Is(err, statuspage.ErrUnreadable):
		return "unreadable answer"
	}
	return "unreachable"
}

func lookupEnv(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], key+"="); ok {
			return v
		}
	}
	return ""
}
