package cli

import (
	"fmt"
	"strings"

	"github.com/JustAzul/cc-msgate/internal/provider"
)

// candidateSpec is one --fallback as the caller wrote it.
type candidateSpec struct {
	provider, model, effort string
}

// fallbackFlag parses one --fallback, provider=<name>[,model=<id>][,effort=<level>],
// and appends it to the call's chain.
type fallbackFlag struct{ list *[]candidateSpec }

func (f fallbackFlag) String() string { return "" }

func (f fallbackFlag) Set(raw string) error {
	values := map[string]string{}
	for _, pair := range strings.Split(raw, ",") {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || key == "" {
			return fmt.Errorf("--fallback needs key=value pairs separated by commas, got %q", raw)
		}
		if key != "provider" && key != "model" && key != "effort" {
			return fmt.Errorf("--fallback: unknown key %q (known: provider, model, effort)", key)
		}
		if _, dup := values[key]; dup {
			return fmt.Errorf("--fallback: %q given twice in %q", key, raw)
		}
		values[key] = value
	}
	if values["provider"] == "" {
		return fmt.Errorf("--fallback needs provider=<name>, got %q", raw)
	}
	*f.list = append(*f.list, candidateSpec{provider: values["provider"], model: values["model"], effort: values["effort"]})
	return nil
}

// fallbackCandidate is a --fallback checked against the registry: the provider
// it names, with the model and effort it runs with.
type fallbackCandidate struct {
	prov          provider.Provider
	model, effort string
}

// resolveFallbacks checks every --fallback of the call the way the primary is
// checked: the provider exists and runs what the call needs. Native flags are a
// provider's own, so a chain that passes them may not leave the primary's
// provider.
func resolveFallbacks(ctx *Context, p parsedTurn, needs provider.Needs) ([]fallbackCandidate, int) {
	var chain []fallbackCandidate
	for i, spec := range p.fallbacks {
		label := fmt.Sprintf("fallback %d (provider %q)", i+1, spec.provider)
		prov, ok := provider.Get(spec.provider)
		if !ok {
			return nil, ctx.Fail(ExitUsage, "fallback %d: unknown provider %q (known: %v)", i+1, spec.provider, provider.Names())
		}
		if err := prov.Capabilities().Unsupported(needs); err != nil {
			return nil, ctx.Fail(ExitUsage, "%s %v", label, err)
		}
		if len(p.passthrough) > 0 && spec.provider != p.provider {
			return nil, ctx.Fail(ExitUsage, "%s: native flags after -- belong to provider %q and cannot be passed with a fallback to another provider", label, p.provider)
		}
		chain = append(chain, fallbackCandidate{prov: prov, model: spec.model, effort: spec.effort})
	}
	return chain, 0
}

// fallbackPlan is one fallback as request.json and a dry run show it.
type fallbackPlan struct {
	Provider string        `json:"provider"`
	Model    *string       `json:"model"`
	Effort   *string       `json:"effort"`
	Plan     provider.Plan `json:"plan"`
	// Missing says why the plan could not be built, such as a binary that is
	// not installed; the run skips such a candidate.
	Missing string `json:"missing,omitempty"`
}
