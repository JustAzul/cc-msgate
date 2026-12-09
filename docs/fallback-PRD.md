# Provider fallback chain, Claude provider and retry policy

## Problem

Codex is the only provider `exec` and `review` can run. When Codex is out of
quota every consumer of the engine fails: the agent types other plugins back,
the review hooks, the code-review skill. Each consumer that wants a second
provider has to build its own fallback. The engine should own it, so a caller
names the providers it accepts, in order, and the engine moves through them.

## Contract

### The chain

A call names a primary and, optionally, fallbacks. The primary is what the
call names today: `--provider`, `--model`, `--effort`. Each fallback is one
`--fallback` flag, repeatable, in order:

```
--fallback provider=<name>[,model=<id>][,effort=<level>]
```

The keys are `provider` (required), `model` and `effort`, each at most once.
An empty model or effort leaves it to the provider. The sandbox, the harness
level, the timeout, the purpose and the attrs are the call's and apply to every
candidate.

- `exec` and `review` take `--fallback`. `send` does not: a conversation
  continues on its own provider, the one whose turn it holds.
- A call with no `--fallback` behaves exactly as before: one candidate, one
  attempt, no retry.
- Every candidate is checked before admission like the primary: a provider that
  is not registered, or that cannot run the command, sandbox, review target or
  harness level, is a usage error (exit 2) naming the candidate.
- Native flags after `--` are provider-specific: a call that passes them with a
  fallback to another provider is a usage error.

The mod: `backType` takes `provider` and `fallback` (an array of
`{ provider, model?, effort? }`), and `run` takes `fallback` for a new
conversation (with a `conversation_id` it is refused). The mod turns each entry
into one `--fallback` flag, so no value may hold a `,` or a `=`. A `follow` type
takes neither.

### Policy

Each failed attempt is classified by the candidate's provider from its error
text (`ClassifyFailure`):

| Failure | What the engine does |
|---|---|
| `quota`, `rate-limit`, `auth` | next candidate at once; the last one failing so fails the call |
| provider binary missing | next candidate at once (same as above) |
| `invalid` (the provider rejects the request: unknown model) | fails the call at once |
| `other` (network, 5xx, crash) | same candidate again, up to 10 attempts in all |
| the call's `--timeout` | ends the call (never retried) |
| cancel or signal | ends the call (never retried) |

The waits before attempts 2 to 10 of one candidate are 5, 15, 30, 60, 120,
240, 480, 960 and 1920 seconds. A retry whose wait would end past the call's
`--timeout` deadline is not made: the call fails and the run says so. A transient
failure that outlasts its 10 attempts fails the call; it does not move to the
next candidate.

A candidate whose provider the health cache holds unavailable — a mark that
has not reached its reset, or an entry younger than its time to live — with
reason `quota-exhausted`, `rate-limited`, `not-logged-in` or `not-installed`,
is skipped without an attempt; so is a fallback whose plan could not be built
because its binary is missing. When no candidate is tried the call fails
without starting a provider: exit 69, `sdk_status` `unavailable`.

A failed attempt classified `quota`, `rate-limit` or `auth` marks its provider
unavailable in the health cache as it ends, as a failed run does today; a later
candidate of the same provider is then skipped, since the limit is the
account's. A cancel that arrives while an attempt ends is kept, so no further
attempt starts.

`invalid` is not in the owner's words, which name quota and "anything else".
An unknown model or a refused request cannot succeed on a retry, and ten
attempts would hold the call for over an hour, so it ends the call.

### What a run records

- `state.json` gains `provider` (the candidate running or that ran last) and
  `attempts`, written as each attempt ends.
- The telemetry record's `provider`, `model` and `effort` are those of the
  candidate that ran last; it gains `attempts` and `fallback_reason`.
- Both are left out of a run of a call with no chain that made one attempt, so
  such a run records exactly what it did before.
- One attempt is `{provider, model, effort, attempt, started_at, duration_ms,
  exit_code, class, action, wait_s, note, error_excerpt}`; `action` is `done`,
  `retry`, `fallback`, `skip` or `stop`; `class` is the failure class
  (`quota`, `rate-limit`, `auth`, `invalid`, `other`), or `timeout`,
  `cancelled`, `missing`, `unavailable` (a skip), or empty for a success;
  `wait_s` is the wait chosen before the next attempt, on a retry.
- The conversation of a call that moves to a candidate after its primary is
  moved to that provider before the attempt, with that candidate's model and
  effort as its defaults and no session yet, so a session the candidate reports
  is recorded under its provider and a `send` continues where the answer came
  from. A conversation that ends on a provider with no `resume` (claude) is not
  resumable: `send` exits 6.
- A failure that exhausts the chain has an `error_excerpt` naming every
  candidate tried and why, and the exit code of the last attempt.
- `status` shows `provider` and `attempts`; `runs` counts the run under the
  provider that ran last.

### The `claude` provider

Runs headless `claude -p` for `exec` and `review`:

- prompt on standard input; `--output-format stream-json --verbose`; `--model`,
  `--effort`; `--settings '{"disableAllHooks": true}'`, `--setting-sources user`
  (a reviewed tree's project settings cannot widen the rules),
  `--strict-mcp-config`, `--no-session-persistence`;
  `AGENT_REVIEW_FALLBACK_CHILD=1` and `AUTO_REFLECTION_LOCK=1` in its
  environment.
- `read-only`: tools Read, Grep, Glob and Bash, with Bash allowed only for
  read-only git commands and a deny list for `gh`, difftool and output-writing
  options; `--permission-mode dontAsk`, so anything else is refused.
- `workspace-write`: Edit and Write added, under `--permission-mode
  acceptEdits`, which accepts edits inside the working directory only.
- These are permission rules, not an operating-system sandbox as Codex has:
  allow rules in the user's own settings still apply.
- `review`: the engine writes the prompt from the target and the model fetches
  the diff itself with git.
- The final `result` event is the output file; its usage is the run's usage
  (input counts cached reads and cache writes); an `is_error` result is the
  error text and fails the run even when `claude` exits 0.
- No `resume`: the session is not kept and its id is not recorded.
- Health: Claude's account has one cache key, `anthropic`, checked by
  Anthropic's status page and marked by the plugin; the `claude` provider reads
  and marks that key and adds none of its own.

## Out of scope

- Consumers (msgate-agents, the review hooks, auto-reflection) adopting the
  flag.
- Cross-provider continuation of a conversation.
- Retrying calls that name no chain.
- Counting the tokens of failed attempts in `stats`: the record's usage is the
  last attempt's.
- A default `--timeout` for a chain: the owner's schedule waits 3,830 s in all,
  and only the call's `--timeout` bounds it.

## Test checklist

- [ ] `--fallback` parses `provider=…,model=…,effort=…`; refuses an unknown key,
  a repeated key, a missing provider, an unknown provider (exit 2)
- [ ] a candidate that cannot run the command/sandbox/harness is refused (exit 2)
- [ ] passthrough with a cross-provider chain is refused (exit 2)
- [ ] `send --fallback` is refused (exit 2)
- [ ] `--dry-run` shows each candidate's plan
- [ ] no chain: one attempt, no `attempts` in state or record, no retry on failure
- [ ] primary rate-limited → fallback runs at once; record shows both attempts,
  provider = fallback, fallback_reason set; conversation moved to the fallback
- [ ] primary and fallback both quota → call fails; excerpt names both; exit of
  the last attempt
- [ ] transient failure then success → 2 attempts, wait 5 s recorded
- [ ] transient failure 10 times → 10 attempts, waits 5…1920 s, then fails
- [ ] a wait that would pass the deadline stops the retries and says so
- [ ] timeout is never retried; cancel during a wait ends the run cancelled
- [ ] invalid request is never retried nor fallen over
- [ ] provider binary missing → next candidate
- [ ] a candidate marked unavailable until a future reset is skipped with no attempt
- [ ] background job follows the same policy (request.json carries the chain)
- [ ] claude: plan per sandbox and command; review prompt per target; events,
  usage and output parsed from stream-json; failure classes; health
- [ ] mod: `backType` accepts and refuses `provider`/`fallback`; the first turn
  and `run` pass `--fallback` flags
