package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/JustAzul/cc-msgate/internal/provider"
	"github.com/JustAzul/cc-msgate/internal/provider/claude"
	"github.com/JustAzul/cc-msgate/internal/store"
)

// runProvidersRefresh checks every provider and writes the cache. It takes the
// refresh lock without waiting: when another refresh holds it, this one has
// nothing to do and exits 0 at once.
func runProvidersRefresh(ctx *Context, args []string) int {
	fset := flag.NewFlagSet("providers refresh", flag.ContinueOnError)
	fset.SetOutput(io.Discard)
	detached := fset.Bool(strings.TrimPrefix(detachedFlag, "--"), false, "")
	positional, err := parseInterspersed(fset, args)
	if err != nil {
		return failFlagParse(ctx, providersUsage, err)
	}
	if len(positional) != 0 {
		return ctx.Fail(ExitUsage, "providers refresh takes no arguments, got %q", positional[0])
	}
	home, err := store.ResolveHome(ctx.Getenv)
	if err != nil {
		return ctx.Fail(ExitInternal, "%v", err)
	}
	st := store.Open(home)
	if *detached {
		if log, err := st.OpenProvidersRefreshLog(); err == nil {
			defer log.Close()
			ctx.Stderr = store.NewTailWriter(log, store.WorkerLogLimit) // what a refresh says stays within the log's bound
		}
	}
	release, err := st.LockProvidersRefresh()
	if errors.Is(err, store.ErrProvidersRefreshLockHeld) {
		refreshLog(ctx, "busy")
		fmt.Fprintln(ctx.Stdout, "providers: another refresh is running")
		return ExitOK
	}
	if err != nil {
		return ctx.Fail(ExitInternal, "locking the provider refresh: %v", err)
	}
	defer release()
	refreshGate(ctx)

	checked := checkAll(ctx)
	now := ctx.Now()
	ranking, ranked := rankSummaryModels(ctx, st, home, now)
	if err := st.UpdateProviders(func(c *store.ProviderCache) {
		c.Providers = mergedEntries(c.Providers, checked, now)
		if ranked {
			c.SummaryModels, c.RankedAt = ranking, &now
		}
	}); err != nil {
		code := ctx.Fail(ExitInternal, "writing the provider cache: %v", err)
		refreshLog(ctx, "failed") // after the report: a test that sees failed finds it written
		return code
	}
	refreshLog(ctx, "ran")
	fmt.Fprintf(ctx.Stdout, "providers: refreshed (%d checked)\n", len(checked))
	return ExitOK
}

// checkAll runs every provider's check at once, since each may wait on a
// process or a page, and returns what each found.
func checkAll(ctx *Context) map[string]store.ProviderEntry {
	names := healthProviders()
	entries := make([]store.ProviderEntry, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entries[i] = entryOf(checkProvider(ctx, name))
		}()
	}
	wg.Wait()
	checked := make(map[string]store.ProviderEntry, len(names))
	for i, name := range names {
		checked[name] = entries[i]
	}
	return checked
}

// checkProvider is one provider's health: Claude by its status page alone, a
// registered provider by its own checks.
func checkProvider(ctx *Context, name string) provider.Health {
	if name == anthropicProvider {
		return checkAnthropic(ctx)
	}
	p, _ := provider.Get(name)
	return provider.CheckHealth(context.Background(), p, ctx.Env)
}

// checkAnthropic is Claude's health from its status page, the one check of
// the anthropic key.
func checkAnthropic(ctx *Context) provider.Health {
	return claude.CheckStatusPage(context.Background(), ctx.Env)
}
