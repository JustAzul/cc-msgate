// The time limit of an agent row's runs, passed to each run as `--timeout`, so
// it bounds the whole call: every attempt, wait and fallback of its chain.
// Nothing here touches the mods API.

// The variable that sets the limit of every row whose type names none.
export const AGENT_TIMEOUT_ENV = 'MSGATE_AGENT_TIMEOUT'
// The limit of a row when neither its type nor the variable sets one: 45 minutes.
export const DEFAULT_AGENT_TIMEOUT_S = 45 * 60
// The longest `--timeout` the binary takes: what its durations hold.
const MAX_TIMEOUT_S = 9223372036

const WHOLE_SECONDS = /^[0-9]+$/

// isLimit tells a limit in seconds a caller may name: a whole number the binary
// takes, 0 meaning no limit.
export const isLimit = (value) => Number.isSafeInteger(value) && value >= 0 && value <= MAX_TIMEOUT_S

// rowLimit is the limit of a row's run in seconds, 0 for none: the type's own
// when it names one, else the variable's, else the default. A variable that is
// not a whole number of seconds is refused rather than replaced by the default:
// { error } says why. An empty variable counts as not set.
export function rowLimit(typeLimit, envValue) {
  if (typeLimit !== undefined) return { seconds: typeLimit }
  if (envValue === undefined || envValue === null || envValue === '') return { seconds: DEFAULT_AGENT_TIMEOUT_S }
  const seconds = Number(envValue)
  if (WHOLE_SECONDS.test(envValue) && isLimit(seconds)) return { seconds }
  return { error: AGENT_TIMEOUT_ENV + ' is ' + JSON.stringify(envValue) + ': it takes a whole number of seconds up to ' + MAX_TIMEOUT_S + ', 0 for no limit' }
}

// limitFlags are the flags of a limit: none for 0.
export function limitFlags(seconds) {
  return seconds > 0 ? ['--timeout', String(seconds)] : []
}
