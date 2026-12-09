package cli

import (
	"fmt"
	"slices"
	"time"

	"github.com/JustAzul/cc-msgate/internal/provider"
	"github.com/JustAzul/cc-msgate/internal/store"
)

// How long a cached health entry is believed: an available provider is looked
// at again sooner than it takes to hurt, an unavailable one sooner still so it
// comes back quickly.
const (
	availableTTL   = 5 * time.Minute
	unavailableTTL = time.Minute
)

// Where a cached entry came from.
const (
	sourceCheck = "check"
	sourceMark  = "mark"
	// sourceNone is what an answer says for a provider with no cached entry.
	sourceNone = "none"
)

// anthropicProvider is Claude's key in the cache. Claude is not a registered
// provider: only its status page is checked, and the plugin marks it.
const anthropicProvider = "anthropic"

// healthProviders is every key the cache can hold, sorted: Claude, plus each
// registered provider that keeps a key of its own.
func healthProviders() []string {
	names := []string{anthropicProvider}
	for _, name := range provider.Names() {
		if _, shared := sharedHealth[name]; !shared {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// healthKey is the cache key that speaks for a provider's availability.
func healthKey(name string) string {
	if key, ok := sharedHealth[name]; ok {
		return key
	}
	return name
}

// holdsMark reports whether e is a mark that has not reached its end, which a
// check never replaces and a reader has no reason to question.
func holdsMark(e store.ProviderEntry, now time.Time) bool {
	return e.Source == sourceMark && e.ResetsAt != nil && e.ResetsAt.After(now)
}

// sharedHealth names, for a provider whose account another cache key speaks
// for, that key: the claude provider runs on the Claude account the plugin
// marks and the status page checks under anthropic, so it keeps no key of its
// own and its failures mark anthropic.
var sharedHealth = map[string]string{"claude": anthropicProvider}

// skippedReasons are the reasons a call's candidate is not tried for while
// the cache holds them: no attempt could succeed before they end.
var skippedReasons = map[string]bool{
	provider.ReasonQuotaExhausted: true, provider.ReasonRateLimited: true,
	provider.ReasonNotLoggedIn: true, provider.ReasonNotInstalled: true,
}

// heldUnavailable is the runner's view of the cache: why a provider is held
// unavailable now, for a reason in skippedReasons, by an entry that is still
// believed, or "" when it is not. A cache that cannot be read holds nothing.
func heldUnavailable(st *store.Store, now func() time.Time, warn func(string)) func(string) string {
	return func(name string) string {
		cache, err := st.ReadProviders()
		if err != nil {
			warn(fmt.Sprintf("reading the provider cache: %v", err))
			return ""
		}
		key := healthKey(name)
		if e, ok := cache.Providers[key]; ok && heldDown(e, now()) {
			return describeDown(key, e)
		}
		return ""
	}
}

func heldDown(e store.ProviderEntry, now time.Time) bool {
	return !e.Available && skippedReasons[e.Reason] && (holdsMark(e, now) || !isStale(e, now))
}

func describeDown(key string, e store.ProviderEntry) string {
	why := key + " " + e.Reason
	if e.ResetsAt != nil {
		why += " until " + e.ResetsAt.UTC().Format(time.RFC3339)
	}
	return why
}

// isStale reports whether e is old enough to be looked at again.
func isStale(e store.ProviderEntry, now time.Time) bool {
	if holdsMark(e, now) {
		return false
	}
	ttl := availableTTL
	if !e.Available {
		ttl = unavailableTTL
	}
	return now.Sub(e.CheckedAt) > ttl
}

// entryOf is the cache entry for what a check found.
func entryOf(h provider.Health) store.ProviderEntry {
	e := store.ProviderEntry{Available: h.Available, Reason: h.Reason, CheckedAt: h.CheckedAt.UTC().Truncate(time.Second), Source: sourceCheck, Skipped: h.Skipped}
	if h.ResetsAt != nil {
		at := h.ResetsAt.UTC().Truncate(time.Second)
		e.ResetsAt = &at
	}
	return e
}

// mergedEntries is the cached entries with the checked ones in their place,
// except where the cache holds a mark that has not reached its end.
func mergedEntries(cached, checked map[string]store.ProviderEntry, now time.Time) map[string]store.ProviderEntry {
	merged := make(map[string]store.ProviderEntry, len(cached)+len(checked))
	for name, entry := range cached {
		merged[name] = entry
	}
	for name, entry := range checked {
		if held, ok := cached[name]; ok && holdsMark(held, now) {
			continue
		}
		merged[name] = entry
	}
	return merged
}
