import { expect, test } from 'claude-code/testing'
import { CALLER, OTHER_CALLER, msgateAs, world } from './kit'

const START = { surface: 'terminal', isInteractive: true, cwd: '/work' } as const
const SECOND_OPINION = { type: 'second-opinion', command: 'exec', promptMode: 'free', model: 'gpt-6.1-sol', effort: 'high', sandbox: 'read-only' }

const registry = (w: ReturnType<typeof world>) => w.state.get('backedTypes')?.value as Record<string, any> | undefined

test('backType marks the caller\'s type as backed and resolves its full name', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)

  const out = await msgateAs(w, 'msgate-agents').backType(SECOND_OPINION)

  expect(out).toEqual({ value: { type: 'msgate-agents:second-opinion' } })
  expect(registry(w)).toEqual({
    'msgate-agents:second-opinion': { command: 'exec', promptMode: 'free', model: 'gpt-6.1-sol', effort: 'high', sandbox: 'read-only' },
  })
})

test('a type with no model, effort or sandbox is stored without them', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)

  await msgateAs(w).backType({ type: 'adhoc', command: 'exec', promptMode: 'free' })

  expect(registry(w)).toEqual({ 'p2:adhoc': { command: 'exec', promptMode: 'free' } })
})

test('a purpose and a stepped the call names are stored with the type, a false stepped included', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)
  const msgate = msgateAs(w, 'msgate-agents')

  await msgate.backType({ ...SECOND_OPINION, type: 'second-opinion-gpt-6-astra', purpose: 'second-opinion', stepped: true })
  await msgate.backType({ type: 'adhoc', command: 'exec', promptMode: 'free', stepped: false })

  expect(registry(w)).toEqual({
    'msgate-agents:second-opinion-gpt-6-astra': { command: 'exec', promptMode: 'free', model: 'gpt-6.1-sol', effort: 'high', sandbox: 'read-only', purpose: 'second-opinion', stepped: true },
    'msgate-agents:adhoc': { command: 'exec', promptMode: 'free', stepped: false },
  })
})

test('a review type is backed with the review-target prompt mode', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)

  const out = await msgateAs(w).backType({ type: 'code-review', command: 'review', promptMode: 'review-target', sandbox: 'workspace-write' })

  expect(out).toEqual({ value: { type: 'p2:code-review' } })
  expect((registry(w))['p2:code-review']).toEqual({ command: 'review', promptMode: 'review-target', sandbox: 'workspace-write' })
})

test('a follow type is backed with the run-id prompt mode and needs no model, effort or sandbox', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)

  const out = await msgateAs(w, 'msgate-agents').backType({ type: 'run', command: 'follow', promptMode: 'run-id' })

  expect(out).toEqual({ value: { type: 'msgate-agents:run' } })
  expect(registry(w)).toEqual({ 'msgate-agents:run': { command: 'follow', promptMode: 'run-id' } })
})

test('a harness the call names is stored with the type, bare on an exec type and lean on a review type included', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)
  const msgate = msgateAs(w, 'msgate-agents')

  await msgate.backType({ type: 'scratch', command: 'exec', promptMode: 'free', harness: 'bare' })
  await msgate.backType({ type: 'code-review', command: 'review', promptMode: 'review-target', harness: 'lean' })
  await msgate.backType({ type: 'plain', command: 'exec', promptMode: 'free', harness: 'full' })

  expect(registry(w)).toEqual({
    'msgate-agents:scratch': { command: 'exec', promptMode: 'free', harness: 'bare' },
    'msgate-agents:code-review': { command: 'review', promptMode: 'review-target', harness: 'lean' },
    'msgate-agents:plain': { command: 'exec', promptMode: 'free', harness: 'full' },
  })
})

test('a provider and a fallback chain the call names are stored with the type, in order', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)
  const fallback = [{ provider: 'claude', model: 'claude-opus-5-5', effort: 'high' }, { provider: 'codex' }]

  await msgateAs(w, 'msgate-agents').backType({ ...SECOND_OPINION, provider: 'codex', fallback })

  expect(registry(w)).toEqual({
    'msgate-agents:second-opinion': { ...SECOND_OPINION_DATA, provider: 'codex', fallback },
  })
})

const SECOND_OPINION_DATA = { command: 'exec', promptMode: 'free', model: 'gpt-6.1-sol', effort: 'high', sandbox: 'read-only' }

const REFUSALS: [string, Record<string, unknown>, string][] = [
  ['an empty provider', { ...SECOND_OPINION, provider: '' }, 'provider'],
  ['a provider that is not text', { ...SECOND_OPINION, provider: 1 }, 'provider'],
  ['a provider on a follow type', { type: 'run', command: 'follow', promptMode: 'run-id', provider: 'codex' }, 'provider'],
  ['a fallback that is not a list', { ...SECOND_OPINION, fallback: { provider: 'claude' } }, 'fallback'],
  ['an empty fallback list', { ...SECOND_OPINION, fallback: [] }, 'fallback'],
  ['a fallback entry with no provider', { ...SECOND_OPINION, fallback: [{ model: 'm' }] }, 'fallback'],
  ['a fallback entry whose model is not text', { ...SECOND_OPINION, fallback: [{ provider: 'claude', model: 5 }] }, 'fallback'],
  ['a fallback entry with an unknown key', { ...SECOND_OPINION, fallback: [{ provider: 'claude', sandbox: 'read-only' }] }, 'fallback'],
  ['a fallback entry holding a comma', { ...SECOND_OPINION, fallback: [{ provider: 'claude', model: 'a,b' }] }, 'fallback'],
  ['a fallback on a follow type', { type: 'run', command: 'follow', promptMode: 'run-id', fallback: [{ provider: 'claude' }] }, 'fallback'],
  ['a type with a space and capitals', { ...SECOND_OPINION, type: 'Bad Type' }, 'type'],
  ['an empty type', { ...SECOND_OPINION, type: '' }, 'type'],
  ['a type starting with a dash', { ...SECOND_OPINION, type: '-x' }, 'type'],
  ['a type of 65 characters', { ...SECOND_OPINION, type: 'a'.repeat(65) }, 'type'],
  ['a type that is not text', { ...SECOND_OPINION, type: 7 }, 'type'],
  ['a command that is none of exec, review and follow', { ...SECOND_OPINION, command: 'watch' }, 'command'],
  ['a follow command with the free prompt mode', { type: 'run', command: 'follow', promptMode: 'free' }, 'promptMode'],
  ['a follow command with the review-target prompt mode', { type: 'run', command: 'follow', promptMode: 'review-target' }, 'promptMode'],
  ['an exec command with the run-id prompt mode', { ...SECOND_OPINION, promptMode: 'run-id' }, 'promptMode'],
  ['a review command with the run-id prompt mode', { ...SECOND_OPINION, command: 'review', promptMode: 'run-id' }, 'promptMode'],
  ['a missing command', { ...SECOND_OPINION, command: undefined }, 'command'],
  ['a command that is a list holding a command', { ...SECOND_OPINION, command: ['exec'] }, 'command'],
  ['a command that is not text', { ...SECOND_OPINION, command: 7 }, 'command'],
  ['a review command with the free prompt mode', { ...SECOND_OPINION, command: 'review', promptMode: 'free' }, 'promptMode'],
  ['an exec command with the review-target prompt mode', { ...SECOND_OPINION, promptMode: 'review-target' }, 'promptMode'],
  ['an unknown prompt mode', { ...SECOND_OPINION, promptMode: 'by-name' }, 'promptMode'],
  ['a model that is not text', { ...SECOND_OPINION, model: 5 }, 'model'],
  ['an empty model', { ...SECOND_OPINION, model: '' }, 'model'],
  ['an effort that is not text', { ...SECOND_OPINION, effort: ['high'] }, 'effort'],
  ['a sandbox of danger-full-access', { ...SECOND_OPINION, sandbox: 'danger-full-access' }, 'sandbox'],
  ['a sandbox that is not text', { ...SECOND_OPINION, sandbox: true }, 'sandbox'],
  ['an empty purpose', { ...SECOND_OPINION, purpose: '' }, 'purpose'],
  ['a purpose that is not text', { ...SECOND_OPINION, purpose: 3 }, 'purpose'],
  ['a stepped that is a word', { ...SECOND_OPINION, stepped: 'yes' }, 'stepped'],
  ['a stepped that is a number', { ...SECOND_OPINION, stepped: 1 }, 'stepped'],
  ['a harness level that is none of full, lean and bare', { ...SECOND_OPINION, harness: 'medium' }, 'harness'],
  ['an empty harness', { ...SECOND_OPINION, harness: '' }, 'harness'],
  ['a harness that is not text', { ...SECOND_OPINION, harness: 1 }, 'harness'],
  ['a bare harness on a review type', { type: 'code-review', command: 'review', promptMode: 'review-target', harness: 'bare' }, 'harness'],
  ['a lean harness on a follow type', { type: 'run', command: 'follow', promptMode: 'run-id', harness: 'lean' }, 'harness'],
  ['a full harness on a follow type', { type: 'run', command: 'follow', promptMode: 'run-id', harness: 'full' }, 'harness'],
]

for (const [name, args, field] of REFUSALS) {
  test(`backType refuses ${name} as msgate:backType:${field} and stores nothing`, async ($, on) => {
    const w = world(on, { backed: {} })
    await $.session.start(START)

    const out = await msgateAs(w).backType(args)

    expect(out).toEqual({ deny: 'msgate:backType:' + field })
    expect(registry(w)).toEqual({})
  })
}

test('backType refuses a call that carries no arguments', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)

  expect(await msgateAs(w).backType(undefined)).toEqual({ deny: 'msgate:backType:type' })
})

test('a later call for the same type replaces its data', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)
  const msgate = msgateAs(w, 'msgate-agents')

  await msgate.backType({ ...SECOND_OPINION, effort: 'high' })
  await msgate.backType({ ...SECOND_OPINION, effort: 'low', sandbox: undefined })

  expect(registry(w)).toEqual({
    'msgate-agents:second-opinion': { command: 'exec', promptMode: 'free', model: 'gpt-6.1-sol', effort: 'low' },
  })
})

test('two plugins backing the same type name keep two entries, each under its own name', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)

  await msgateAs(w).backType({ ...SECOND_OPINION, effort: 'low' })
  await msgateAs(w, OTHER_CALLER).backType({ ...SECOND_OPINION, effort: 'high' })

  const types = registry(w)
  expect(Object.keys(types).sort()).toEqual(['p2:second-opinion', 'p3:second-opinion'])
  expect(types['p2:second-opinion'].effort).toBe('low')
  expect(types['p3:second-opinion'].effort).toBe('high')
})

test('backed types stay when the engine\'s module loads again', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)
  await msgateAs(w, 'msgate-agents').backType(SECOND_OPINION)

  const reloaded = msgateAs(w, 'msgate-agents')
  await reloaded.backType({ type: 'adhoc', command: 'exec', promptMode: 'free' })

  expect(Object.keys(registry(w)).sort()).toEqual(['msgate-agents:adhoc', 'msgate-agents:second-opinion'])
})

test('six calls made together are all stored', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)
  const msgate = msgateAs(w, 'msgate-agents')
  const types = ['second-opinion', 'code-review', 'cross-check', 'expert-persona', 'delegation', 'adhoc']

  await Promise.all(types.map((type) => msgate.backType({ type, command: 'exec', promptMode: 'free' })))

  expect(Object.keys(registry(w)).sort()).toEqual(types.map((type) => 'msgate-agents:' + type).sort())
})
