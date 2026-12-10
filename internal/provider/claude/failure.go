package claude

import (
	"strings"

	"github.com/JustAzul/cc-msgate/internal/provider"
)

var _ provider.FailureClassifier = adapter{}

// failureMarkers are the pieces of Claude's own messages that tell a class. The
// classes are tried in order, so a message that fits two reads as the first.
// An account-level refusal can arrive as an invalid_request_error, so the
// account classes come before invalid and carry the texts of those refusals.
var failureMarkers = []struct {
	class   provider.FailureClass
	markers []string
}{
	{provider.FailureRateLimit, []string{
		"usage limit reached",
		"hit your limit",
		"rate_limit_error",
		"rate limit",
		"api error: 429",
		"too many requests",
	}},
	{provider.FailureQuota, []string{
		"credit balance is too low",
		"out of extra usage",
		"api usage limits",
		"regain access on",
		"quota",
	}},
	{provider.FailureAuth, []string{
		"invalid api key",
		"please run /login",
		"not logged in",
		"oauth token has expired",
		"authentication_error",
		"api error: 401",
		"organization has been disabled",
	}},
	{provider.FailureInvalid, []string{
		"issue with the selected model",
		"invalid_request_error",
		"model not found",
		// Requests Claude Code refuses the same way on every try: a native
		// option it does not know, a prompt past the model's context.
		"error: unknown option",
		"prompt is too long",
	}},
}

// ClassifyFailure is the class of a failed run's error text, matched ignoring
// case against the markers of Claude's known messages. A transient failure
// (overloaded, a server error, a dropped connection) and anything unknown is
// other.
func (adapter) ClassifyFailure(errText string) provider.FailureClass {
	text := strings.ToLower(errText)
	for _, group := range failureMarkers {
		for _, marker := range group.markers {
			if strings.Contains(text, marker) {
				return group.class
			}
		}
	}
	return provider.FailureOther
}
