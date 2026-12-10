// The agent types the engine answers: a plugin backs one of its own types with
// the data the engine needs to run it, and the registry lives in the session's
// state, so an engine reload keeps it. Only the state calls touch the mods API;
// the validation is pure.

// The registry is the state value { plugin: 'msgate', key: 'backedTypes' }: an
// object of backed types by full type ("<plugin>:<type>"). The reference is
// spelled at each call, which is how the engine lists the state a module touches.

import { isChain } from './fallback.js'
import { isLimit } from './limit.js'

const TYPE_PATTERN = /^[a-z0-9][a-z0-9-]{0,63}$/
// The prompt mode each command reads its prompt in: a review reads a target, a
// follow reads the id of a run, and only those do.
const PROMPT_MODE_OF = { exec: 'free', review: 'review-target', follow: 'run-id' }
const SANDBOXES = ['read-only', 'workspace-write']
const HARNESSES = ['full', 'lean', 'bare']
// A write that another one beat is made again on the new value; this many tries.
const WRITE_ATTEMPTS = 20

const isText = (value) => typeof value === 'string' && value !== ''
const isOptionalText = (value) => value === undefined || isText(value)

function invalidSettings(call) {
  if (!isOptionalText(call.model)) return 'model'
  if (!isOptionalText(call.effort)) return 'effort'
  return call.sandbox !== undefined && !SANDBOXES.includes(call.sandbox) ? 'sandbox' : null
}

// A harness is one of the levels; a review has no bare one, and a follow runs
// nothing of its own, so it has none.
function invalidHarness(call) {
  if (call.harness === undefined) return null
  if (!HARNESSES.includes(call.harness) || call.command === 'follow') return 'harness'
  return call.command === 'review' && call.harness === 'bare' ? 'harness' : null
}

// A provider and a fallback chain pick who answers a run; a follow runs nothing
// of its own, so it takes neither.
function invalidProvider(call) {
  if (call.provider === undefined) return null
  return isText(call.provider) && call.command !== 'follow' ? null : 'provider'
}

function invalidFallback(call) {
  if (call.fallback === undefined) return null
  return isChain(call.fallback) && call.command !== 'follow' ? null : 'fallback'
}

// A time limit is in whole seconds, 0 for none; a follow runs nothing of its
// own, so it takes none.
function invalidTimeout(call) {
  if (call.timeout === undefined) return null
  return isLimit(call.timeout) && call.command !== 'follow' ? null : 'timeout'
}

const invalidRouting = (call) => invalidProvider(call) ?? invalidFallback(call) ?? invalidTimeout(call)

const invalidPurpose = (call) => (isOptionalText(call.purpose) ? null : 'purpose')
const invalidStepped = (call) => (call.stepped === undefined || typeof call.stepped === 'boolean' ? null : 'stepped')
const invalidDescription = (call) => invalidPurpose(call) ?? invalidStepped(call)

// The first field of a backType call that is not acceptable, or null.
function invalidField(args) {
  const call = typeof args === 'object' && args !== null ? args : {}
  if (typeof call.type !== 'string' || !TYPE_PATTERN.test(call.type)) return 'type'
  if (typeof call.command !== 'string' || !Object.hasOwn(PROMPT_MODE_OF, call.command)) return 'command'
  if (call.promptMode !== PROMPT_MODE_OF[call.command]) return 'promptMode'
  return invalidSettings(call) ?? invalidHarness(call) ?? invalidRouting(call) ?? invalidDescription(call)
}

// backedData checks a backType call and returns the data the registry keeps for
// it (the settings it did not name left out), or the field that is refused.
export function backedData(args) {
  const field = invalidField(args)
  if (field !== null) return { field }
  const data = { command: args.command, promptMode: args.promptMode }
  for (const name of ['model', 'effort', 'sandbox', 'harness', 'provider', 'fallback', 'timeout', 'purpose', 'stepped']) {
    if (args[name] !== undefined) data[name] = args[name]
  }
  return { data }
}

const isRegistry = (value) => typeof value === 'object' && value !== null && !Array.isArray(value)

// backedTypeOf is the data a full type is backed with, or null when it is not
// backed. A registry that is damaged backs nothing.
export async function backedTypeOf($, fullType) {
  const { value } = await $.state.get({ plugin: 'msgate', key: 'backedTypes' })
  if (!isRegistry(value) || !Object.hasOwn(value, fullType)) return null
  return value[fullType]
}

// backType records a full type with its data, replacing an earlier record of the
// same type. The write is conditional on the version read, so calls made
// together keep each other's types.
export async function backType($, fullType, data) {
  for (let attempt = 0; attempt < WRITE_ATTEMPTS; attempt += 1) {
    const { value, version } = await $.state.get({ plugin: 'msgate', key: 'backedTypes' })
    const types = isRegistry(value) ? value : {}
    const written = await $.state.set({ plugin: 'msgate', key: 'backedTypes' }, { ...types, [fullType]: data }, { ifVersion: version })
    if (written.isSet) return
  }
  throw new Error('the backed types were written by others ' + WRITE_ATTEMPTS + ' times in a row')
}
