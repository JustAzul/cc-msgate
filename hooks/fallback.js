// A fallback chain: the candidates the engine tries, in order, when the first
// provider of a call is out of quota, rate-limited or logged out. Each candidate
// becomes one `--fallback provider=<name>[,model=<id>][,effort=<level>]` flag,
// so a value may hold neither the comma nor the equals sign that flag splits on.

const CANDIDATE_KEYS = ['provider', 'model', 'effort']

const isFlagText = (value) => typeof value === 'string' && value !== '' && !/[,=]/.test(value)
const isOptionalFlagText = (value) => value === undefined || isFlagText(value)

function isCandidate(entry) {
  if (typeof entry !== 'object' || entry === null || Array.isArray(entry)) return false
  if (!Object.keys(entry).every((key) => CANDIDATE_KEYS.includes(key))) return false
  return isFlagText(entry.provider) && isOptionalFlagText(entry.model) && isOptionalFlagText(entry.effort)
}

// isChain says whether a value is a non-empty list of candidates.
export const isChain = (value) => Array.isArray(value) && value.length > 0 && value.every(isCandidate)

export const CHAIN_SHAPE = 'a non-empty list of { provider, model?, effort? } whose values hold no "," or "="'

// fallbackFlags turns a chain into its flags, one per candidate, in order.
export function fallbackFlags(chain) {
  return chain.flatMap((entry) => {
    const pairs = CANDIDATE_KEYS.filter((key) => entry[key] !== undefined).map((key) => key + '=' + entry[key])
    return ['--fallback', pairs.join(',')]
  })
}
