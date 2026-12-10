package claude_test

import (
	"testing"

	"github.com/JustAzul/cc-msgate/internal/provider"
	"github.com/JustAzul/cc-msgate/internal/provider/claude"
)

func TestClassifyFailure(t *testing.T) {
	c, ok := claude.New().(provider.FailureClassifier)
	if !ok {
		t.Fatal("the claude adapter does not declare the failure port")
	}
	cases := []struct {
		name, text string
		want       provider.FailureClass
	}{
		{"usage limit", "Claude AI usage limit reached|1793000000", provider.FailureRateLimit},
		{"hit your limit", "You've hit your limit · resets 3pm", provider.FailureRateLimit},
		{"rate limit error", `{"type":"rate_limit_error","message":"slow down"}`, provider.FailureRateLimit},
		{"rate limit text", "Request rejected: rate limit exceeded", provider.FailureRateLimit},
		{"api 429", "API Error: 429 {\"error\":{}}", provider.FailureRateLimit},
		{"too many requests", "Too Many Requests", provider.FailureRateLimit},
		{"credit balance", "Credit balance is too low", provider.FailureQuota},
		{"extra usage", "You're out of extra usage", provider.FailureQuota},
		{"quota", "Quota exceeded for this organization", provider.FailureQuota},
		{"an API spend limit sent as an invalid request", `API Error: 400 {"type":"error","error":{"type":"invalid_request_error","message":"You have reached your specified API usage limits. You will regain access on 2027-01-01 at 00:00 UTC."}}`, provider.FailureQuota},
		{"a disabled organization sent as an invalid request", `API Error: 400 {"type":"error","error":{"type":"invalid_request_error","message":"This organization has been disabled."}}`, provider.FailureAuth},
		{"invalid api key", "Invalid API key · Fix external API key", provider.FailureAuth},
		{"login", "Please run /login · API Error: 401", provider.FailureAuth},
		{"not logged in", "Not logged in", provider.FailureAuth},
		{"expired token", "OAuth token has expired", provider.FailureAuth},
		{"authentication error", `{"type":"authentication_error"}`, provider.FailureAuth},
		{"api 401", "API Error: 401", provider.FailureAuth},
		{"unknown model", "There's an issue with the selected model (nope). It may not exist or you may not have access to it.", provider.FailureInvalid},
		{"invalid request", `{"type":"invalid_request_error","message":"bad"}`, provider.FailureInvalid},
		{"model not found", "model not found: nope", provider.FailureInvalid},
		{"an unknown native option", "error: unknown option '--bogus-option'", provider.FailureInvalid},
		{"a prompt too long for the model", "Prompt is too long", provider.FailureInvalid},
		{"the limit class wins over a quota mention", "usage limit reached, quota resets later", provider.FailureRateLimit},
		{"overloaded", `{"type":"overloaded_error","message":"Overloaded"}`, provider.FailureOther},
		{"server error", "API Error: 500 Internal server error", provider.FailureOther},
		{"overloaded status", "API Error: 529", provider.FailureOther},
		{"a reset connection", "read tcp 10.0.0.1:443: connection reset by peer", provider.FailureOther},
		{"a timeout", "the provider timed out after 5m0s", provider.FailureOther},
		{"an empty text", "", provider.FailureOther},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.ClassifyFailure(tc.text); got != tc.want {
				t.Errorf("class = %q, want %q", got, tc.want)
			}
		})
	}
}
