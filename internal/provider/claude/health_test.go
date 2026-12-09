package claude_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/JustAzul/cc-msgate/internal/provider"
	"github.com/JustAzul/cc-msgate/internal/provider/claude"
)

// checkHealth runs the Claude adapter's health check under env and bounds the
// instant it stamps: it returns the health and fails the test when CheckedAt is
// not within the call, in UTC.
func checkHealth(t *testing.T, env []string) provider.Health {
	t.Helper()
	return checkHealthWithin(t, context.Background(), env)
}

// checkHealthWithin is checkHealth under ctx.
func checkHealthWithin(t *testing.T, ctx context.Context, env []string) provider.Health {
	t.Helper()
	before := time.Now()
	got := claude.CheckStatusPage(ctx, env)
	after := time.Now()
	if got.CheckedAt.Before(before) || got.CheckedAt.After(after) || got.CheckedAt.Location() != time.UTC {
		t.Errorf("CheckedAt = %v, want an instant in UTC between %v and %v", got.CheckedAt, before, after)
	}
	return got
}

// statusEnv is an environment with the fake Claude on the PATH and the status
// page at url.
func statusEnv(url string) []string {
	return []string{"PATH=" + fakeBinDir, claude.StatusURLEnv + "=" + url}
}

// statusPage serves a summary.json listing the Anthropic components the adapter
// watches at the given statuses, and returns its URL.
func statusPage(t *testing.T, api, code string) string {
	t.Helper()
	body := `{"components":[{"name":"claude.ai","status":"major_outage"},` +
		`{"name":"Claude API (api.anthropic.com)","status":"` + api + `"},` +
		`{"name":"Claude Code","status":"` + code + `"}]}`
	return serve(t, body)
}

func serve(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestTheAdapterLeavesItsHealthToTheAnthropicKey(t *testing.T) {
	if _, ok := claude.New().(provider.HealthChecker); ok {
		t.Error("the claude adapter declares a health check: the cache would hold a second key for one Claude account")
	}
}

func TestHealthIsAnOutageWhenAWatchedComponentIsAtMajorOutage(t *testing.T) {
	for name, url := range map[string]string{
		"the API":     statusPage(t, "major_outage", "operational"),
		"Claude Code": statusPage(t, "operational", "major_outage"),
	} {
		got := checkHealth(t, statusEnv(url))

		if got.Available || got.Reason != "provider-outage" || got.ResetsAt != nil || len(got.Skipped) != 0 {
			t.Errorf("%s: health = %+v, want unavailable, provider-outage, no reset", name, got)
		}
	}
}

func TestHealthStaysAvailableOnALesserStatus(t *testing.T) {
	got := checkHealth(t, statusEnv(statusPage(t, "partial_outage", "degraded_performance")))

	if !got.Available || got.Reason != "" || len(got.Skipped) != 0 {
		t.Errorf("health = %+v, want available with no reason (claude.ai is not watched)", got)
	}
}

func TestHealthIsAvailableWithReasonUnknownWhenThePageSaysNothing(t *testing.T) {
	cases := []struct {
		name, url string
		skipped   []string
	}{
		{"unreachable", "http://127.0.0.1:1/summary.json", []string{"status page: unreachable"}},
		{"unreadable", serve(t, "<html>maintenance</html>"), []string{"status page: unreadable answer"}},
		{"switched off", "off", nil},
	}
	for _, c := range cases {
		got := checkHealth(t, statusEnv(c.url))

		if !got.Available || got.Reason != "unknown" || got.ResetsAt != nil || !slices.Equal(got.Skipped, c.skipped) {
			t.Errorf("%s: health = %+v, want available, unknown, skipped %q", c.name, got, c.skipped)
		}
	}
}

func TestHealthGivesUpOnASlowPage(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	got := checkHealthWithin(t, ctx, statusEnv(srv.URL))

	if want := []string{"status page: timed out"}; !got.Available || got.Reason != "unknown" || !slices.Equal(got.Skipped, want) {
		t.Errorf("health = %+v, want available, unknown, skipped %q", got, want)
	}
}

func TestTheStatusConstantsAreExported(t *testing.T) {
	if claude.StatusURLEnv != "MSGATE_STATUS_URL_ANTHROPIC" || claude.DefaultStatusURL != "https://status.claude.com/api/v2/summary.json" {
		t.Errorf("env %q, url %q", claude.StatusURLEnv, claude.DefaultStatusURL)
	}
	want := []string{"Claude API (api.anthropic.com)", "Claude Code"}
	if !slices.Equal(claude.StatusComponents, want) {
		t.Errorf("components = %q, want %q", claude.StatusComponents, want)
	}
}
