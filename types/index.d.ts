// The msgate plugin's contract: the interface it adds to `$` and the values
// it keeps in the session's $.state.

/** The providers a completion can be asked of today. */
export type MsgateProvider = 'anthropic' | 'codex'

/** The versions of this call's contract that msgate answers: 1. */
export type MsgateContract = 1

/**
 * What a caller says about a completion, besides the request itself.
 * Fields this version does not know are ignored.
 */
export type MsgateCompleteMeta = {
  /** The version of the contract the caller speaks. Anything else is denied before the model is called. */
  contract: MsgateContract
  /**
   * The call's stable name, recorded as the model call's call_id: the same id
   * is counted once. Matches [A-Za-z0-9][A-Za-z0-9:._-]{0,199}. A call whose id is
   * already in flight is denied before the model is called.
   */
  callId: string
  /**
   * Whose model answers. Left out it is `anthropic`; `codex` is answered by the
   * `msgate complete` command; any other is denied before the model is called,
   * so the caller can make the call itself.
   */
  provider?: MsgateProvider
  /**
   * Recorded with the model call. A key matches [a-z_]{1,32} and a value is at
   * most 200 characters; an entry that does not, and every entry past the
   * sixteenth, is left out of the record and never stops the call.
   */
  attrs?: { readonly [key: string]: string }
}

/**
 * How much of the provider's own instructions and tools a run keeps: `full`
 * (the default), `lean` (instruction layers off, tools kept) or `bare` (tools
 * off too).
 */
export type MsgateHarness = 'full' | 'lean' | 'bare'

/**
 * One candidate of a fallback chain. Each becomes one
 * `--fallback provider=<name>[,model=<id>][,effort=<level>]` flag, so no value
 * holds a `,` or a `=`, and a candidate has no other key.
 */
export type MsgateFallbackCandidate = {
  provider: string
  model?: string
  effort?: string
}

/**
 * The candidates the engine tries, in order, after the first provider of a new
 * conversation: on quota, rate-limit or login failures it moves to the next one;
 * other failures are retried on the same one. Non-empty.
 */
export type MsgateFallbackChain = MsgateFallbackCandidate[]

/** What a plugin backs one of its agent types with; see `backType`. */
export type MsgateBackedType = {
  command: 'exec' | 'review' | 'follow'
  promptMode: 'free' | 'review-target' | 'run-id'
  model?: string
  effort?: string
  sandbox?: 'read-only' | 'workspace-write'
  /**
   * The harness the type's runs carry. A review type has no `bare`, and a
   * `follow` type none; a follow-up leaves the level to its conversation.
   */
  harness?: MsgateHarness
  /** The provider of the type's first turns; left out, the engine's default. Not on a `follow` type. */
  provider?: string
  /** The candidates after `provider`; not on a `follow` type. */
  fallback?: MsgateFallbackChain
  /** The purpose the type's runs are recorded with; left out, the type's own name. */
  purpose?: string
  /** Whether the type's agents follow the run in several steps; see `backType`. */
  stepped?: boolean
}

/**
 * The arguments of `backType`. `type` matches ^[a-z0-9][a-z0-9-]{0,63}$; `exec`
 * needs the `free` prompt mode, `review` the `review-target` one and `follow` the
 * `run-id` one; `model`, `effort` and `sandbox` are the settings the engine runs
 * the type's agents with, and a `follow` type needs none; `harness` is not
 * `bare` on a review type and not given on a `follow` type; `provider` is
 * non-empty text and `fallback` a chain, neither on a `follow` type; `purpose`
 * is non-empty text and `stepped` a boolean.
 */
export type MsgateBackTypeArgs = MsgateBackedType & { type: string }

/** The arguments of `run`; the same as the run tool's. */
export type MsgateRunArgs = {
  prompt: string
  /** Continues that conversation; left out, a new one starts. */
  conversation_id?: string
  purpose?: string
  provider?: string
  model?: string
  effort?: string
  sandbox?: 'read-only' | 'workspace-write'
  /** Left out, the CLI's default and the conversation's stored level apply. */
  harness?: MsgateHarness
  cwd?: string
  /** Only for a new conversation: one continued stays on its own provider. */
  fallback?: MsgateFallbackChain
}

export type MsgateRunResult = {
  conversation_id: string
  run_id: string
  /** True when the run continued the conversation the call named. */
  continued: boolean
}

/** A run that asks to be shown and has no hidden row; see `flaggedRuns`. */
export type MsgateFlaggedRun = {
  run_id: string
  /** The run's purpose, `''` when it has none. */
  purpose: string
  source: string
  /** When the run started, `null` before it has. */
  started_at: string | null
}

/** One model of a provider's catalog, as the provider lists it. */
export type MsgateModel = {
  id: string
  name: string
  visibility: string
}

/** The catalog of a provider that can take work. */
export type MsgateModelsAvailable = {
  provider: string
  /** In the order the provider lists them. */
  models: MsgateModel[]
  available: true
  /**
   * When the provider's health was last checked, as an RFC 3339 instant. Absent
   * when it never was, or when the providers listing could not be read: a
   * provider with no word against it counts as available.
   */
  checked_at?: string
}

/** A provider that cannot take work now: no models, and why. */
export type MsgateModelsUnavailable = {
  provider: string
  models: []
  available: false
  /** `not-installed`, `not-logged-in`, `rate-limited`, `quota-exhausted` or `provider-outage`. */
  reason: string
  /** When the provider was found unavailable, as an RFC 3339 instant. */
  checked_at: string
}

/**
 * What `models()` answers. The catalog of a provider is read once per load; its
 * availability is read again once the answer held is older than 5 minutes (1
 * minute while a provider is unavailable), so a consumer that wants it current
 * calls `models()` again instead of keeping the first answer.
 */
export type MsgateModels = MsgateModelsAvailable | MsgateModelsUnavailable

/** A run as `status --json` prints it: these keys, and others the binary adds. */
export type MsgateRun = {
  run_id: string
  conversation_id: string
  state: string
  outcome: string | null
  purpose?: string
  /** `plugin:<caller>` for a run started through this interface. */
  source: string
  output_path: string
  [key: string]: unknown
}

declare module 'claude-code' {
  interface EngineInterface {
    msgate: {
      /**
       * The completion `$.model.complete(request)` would make, and its result
       * exactly: the same request, the same arms (answered, api-error,
       * empty-reply, aborted), the request's timeoutMs included. A call that
       * used tokens is recorded for the session that runs it, with the caller's
       * plugin as the source (`mod:<plugin>`), on a best-effort basis.
       *
       * It rejects only with `msgate:pre-model:<why>`, the model never called,
       * or `msgate:after-model:<why>`, the model called; <why> matches
       * [a-z0-9-]+. A message of any other form says nothing about whether the
       * model was called.
       *
       * With `meta.provider: 'codex'` the completion is Codex's, run bare. It
       * honours `prompt` (a string, or text blocks joined), `system`, `model`,
       * `effort` and `timeoutMs`, and ignores cache marks and `maxTokens`. It
       * refuses, before anything is run, a request with `tools` or `images`, a
       * block that is not text, or an empty prompt: `msgate:pre-model:request`.
       * The arms are the same: `answered`, `empty-reply`, `api-error` (status
       * 429 when Codex rate-limits, else null) and `aborted` (the caller's
       * signal, or `timeoutMs`). `usage` is `input_tokens` uncached,
       * `cache_read_input_tokens` cached and `output_tokens` with its reasoning;
       * `cache_creation_input_tokens` is 0. The command records the call (provider
       * `codex`), not the plugin.
       */
      complete: (args: { request: ModelCompleteRequest; meta: MsgateCompleteMeta }) => Promise<ModelCompleteResult>
      /**
       * Marks the caller's agent type `<caller>:<type>` as one the engine
       * answers, replacing an earlier call for the same type, and resolves that
       * full type. A plugin can back only its own types. It rejects with
       * `msgate:backType:<field>` naming the first argument it refuses (type,
       * command, promptMode, model, effort, sandbox, purpose or stepped).
       */
      backType: (args: MsgateBackTypeArgs) => Promise<{ type: string }>
      /**
       * The engine's release version, for example `1.0.0`. It rejects with
       * `msgate:version:unavailable` when the engine's binary cannot report it.
       */
      version: () => Promise<string>
      /**
       * Starts a background job like the run tool, with the source
       * `plugin:<caller>`. The engine does not deliver its result to Claude: the
       * caller reads it with `jobs`. It rejects with `msgate:run:<why>`.
       */
      run: (args: MsgateRunArgs) => Promise<MsgateRunResult>
      /**
       * `list` resolves the runs the caller admitted through `run` this session (the
       * 200 most recent), newest first, read by id; `status` one such
       * run; `result` its output (cut at 64 KiB, with a note naming the file);
       * `cancel` the confirmation of the request. `status`, `result` and
       * `cancel` reject a run the caller did not start with `msgate:jobs:not-yours`.
       * Other refusals are `msgate:jobs:<why>`.
       */
      jobs: {
        (args: { action: 'list' }): Promise<{ runs: MsgateRun[] }>
        (args: { action: 'status'; run_id: string }): Promise<MsgateRun>
        (args: { action: 'result' | 'cancel'; run_id: string }): Promise<string>
      }
      /**
       * The session's runs that asked to be shown with `--agent-feedback`, are
       * not finished, have a source other than `agent` and have no hidden row.
       * It rejects with `msgate:flaggedRuns:failed`.
       */
      flaggedRuns: () => Promise<MsgateFlaggedRun[]>
      /**
       * The model catalog of a provider (`codex` when none is named), as the
       * provider lists it, with whether the provider is available. The engine
       * reads a catalog once per load and keeps it; a read that failed is made
       * again by the next call. Availability comes from `msgate providers` and is
       * read again once the answer held is older than its time to live, so call
       * `models()` again rather than keeping the first answer. A provider that is
       * not available answers no models and a `reason`; a missing binary answers
       * `reason: 'not-installed'`. It rejects with `msgate:models:failed` when
       * the catalog of an available provider cannot be read.
       */
      models: (args?: { provider?: string }) => Promise<MsgateModels>
    }
  }

  interface PluginState {
    'msgate': {
      // The band's lines: one for each run another caller started with
      // --agent-feedback that is still going, as the band shows it.
      hookRuns: { run_id: string; text: string }[]
      // The ids of the runs announced as spawned, newest last, at most 500.
      spawnNotified: string[]
      // The agent types the engine answers, by full type (`<plugin>:<type>`),
      // written by `backType`.
      backedTypes: { [fullType: string]: MsgateBackedType }
      // The run ids each plugin admitted through `run`, oldest first, at most 200
      // per plugin: what `jobs` lists.
      admittedRuns: { [plugin: string]: string[] }
      // The run each hidden row follows, by agent id, oldest row first, at most
      // 200: the rows the engine answers.
      hiddenRows: { [agentId: string]: string }
      // The effort an Agent call asked for, by the id of the agent it started:
      // the row's first turn runs with it instead of the type's, takes it once,
      // and leaves null. It is in the state so that a reload between the spawn
      // and the first turn loses nothing.
      agentEfforts: StateFamily<string | null>
    }
  }
}
