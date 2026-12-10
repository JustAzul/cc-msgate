import { expect, test } from 'claude-code/testing'
import { SESSION, msgateAs, ok, step, world } from './kit'

const START = { surface: 'terminal', isInteractive: true, cwd: '/work' } as const
const HANDOFF_FAILED = 'msgate: the hand-off to the agent failed, so this is not its answer.'
const ROW_FLAGS = ['--background', '--json', '--purpose', 'scratch', '--source', 'agent', '--session-id', SESSION]
const SEND_FLAGS = ['--background', '--json', '--source', 'agent', '--session-id', SESSION]
const SCRATCH = { command: 'exec', promptMode: 'free', sandbox: 'read-only' }
const DEFAULT_LIMIT = ['--timeout', '2700']

function admitted() {
  return ok(JSON.stringify({ conversation_id: 'conv-1', run_id: 'run-1', state: 'running', sdk_status: 'ok', exit_code: 0 }))
}

function finished() {
  return ok(JSON.stringify({
    run_id: 'run-1', conversation_id: 'conv-1', state: 'done', outcome: 'ok', error_excerpt: null,
    output_path: '/state/runs/run-1/output.md',
  }))
}

function engine(argv: string[]) {
  const command = argv[1]
  if (command === 'exec' || command === 'send' || command === 'review') return admitted()
  if (command === 'wait' || command === 'status') return finished()
  if (command === 'result') return ok('done')
  if (command === 'progress') return ok(JSON.stringify({ run_id: 'run-1', state: 'done', next: Number(argv[4]), entries: [] }))
  if (command === 'eta') return ok(JSON.stringify({ basis: 'none' }))
  throw new Error('unexpected msgate call: ' + argv.join(' '))
}

const delivered = (out: any): string => out.result.toolUses[0].input.message
const turns = (w: any, command: string): string[][] => w.runs.filter((r: any) => r.argv[1] === command).map((r: any) => r.argv.slice(1))
// The two argv entries right after a first turn's job flags.
const limitOf = (argv: string[]) => argv.slice(ROW_FLAGS.length + 1, ROW_FLAGS.length + 3)

// rowWorld is a session with one row of p2:scratch, backed as a read-only exec
// type plus `backed`, whose first turn asks a question.
function rowWorld(on: any, backed: Record<string, unknown> = {}) {
  const w = world(on, { backed: { 'p2:scratch': { ...SCRATCH, ...backed } } })
  w.respond = engine
  w.agents.push({ id: 'ag-1', type: 'p2:scratch' })
  w.messages['ag-1'] = [{ role: 'user', text: 'q' }]
  return w
}

// followUp makes the row's next turn a SendMessage and steps it.
async function followUp($: any, w: any) {
  w.messages['ag-1'] = [{ role: 'user', text: 'q' }, { role: 'assistant', text: 'done' }, { role: 'user', text: 'and then?' }]
  return step($, 'ag-1', { turnId: 'turn-2' })
}

test('a row runs every turn under the 45-minute default limit when nothing sets one', async ($, on) => {
  const w = rowWorld(on)
  await $.session.start(START)

  await step($, 'ag-1')
  await followUp($, w)

  expect(turns(w, 'exec')).toEqual([['exec', ...ROW_FLAGS, ...DEFAULT_LIMIT, '--settings-source', 'profile', '--sandbox', 'read-only', '-']])
  expect(turns(w, 'send')).toEqual([['send', 'conv-1', ...SEND_FLAGS, ...DEFAULT_LIMIT, '-']])
})

test('a review row runs under the limit too', async ($, on) => {
  const w = world(on, { backed: { 'p2:code-review': { command: 'review', promptMode: 'review-target' } } })
  w.respond = engine
  w.agents.push({ id: 'ag-1', type: 'p2:code-review' })
  w.messages['ag-1'] = [{ role: 'user', text: 'uncommitted' }]
  await $.session.start(START)

  await step($, 'ag-1')

  expect(turns(w, 'review')).toEqual([['review', '--uncommitted', '--background', '--json', '--purpose', 'code-review', '--source', 'agent', '--session-id', SESSION, ...DEFAULT_LIMIT, '--settings-source', 'profile']])
})

test('MSGATE_AGENT_TIMEOUT sets the limit of every turn, in seconds', async ($, on) => {
  const w = rowWorld(on)
  w.env.set('MSGATE_AGENT_TIMEOUT', '600')
  await $.session.start(START)

  await step($, 'ag-1')
  await followUp($, w)

  expect(limitOf(turns(w, 'exec')[0]!)).toEqual(['--timeout', '600'])
  expect(turns(w, 'send')).toEqual([['send', 'conv-1', ...SEND_FLAGS, '--timeout', '600', '-']])
})

test('MSGATE_AGENT_TIMEOUT of 0 runs the row with no limit', async ($, on) => {
  const w = rowWorld(on)
  w.env.set('MSGATE_AGENT_TIMEOUT', '0')
  await $.session.start(START)

  await step($, 'ag-1')
  await followUp($, w)

  expect(turns(w, 'exec')[0]).not.toContain('--timeout')
  expect(turns(w, 'send')).toEqual([['send', 'conv-1', ...SEND_FLAGS, '-']])
})

test('an empty MSGATE_AGENT_TIMEOUT counts as not set', async ($, on) => {
  const w = rowWorld(on)
  w.env.set('MSGATE_AGENT_TIMEOUT', '')
  await $.session.start(START)

  await step($, 'ag-1')

  expect(limitOf(turns(w, 'exec')[0]!)).toEqual(DEFAULT_LIMIT)
})

test('the limit a type is backed with wins over MSGATE_AGENT_TIMEOUT, on every turn', async ($, on) => {
  const w = rowWorld(on, { timeout: 120 })
  w.env.set('MSGATE_AGENT_TIMEOUT', '600')
  await $.session.start(START)

  await step($, 'ag-1')
  await followUp($, w)

  expect(limitOf(turns(w, 'exec')[0]!)).toEqual(['--timeout', '120'])
  expect(turns(w, 'send')).toEqual([['send', 'conv-1', ...SEND_FLAGS, '--timeout', '120', '-']])
})

test('a type backed with a limit of 0 runs with none, whatever MSGATE_AGENT_TIMEOUT says', async ($, on) => {
  const w = rowWorld(on, { timeout: 0 })
  w.env.set('MSGATE_AGENT_TIMEOUT', '600')
  await $.session.start(START)

  await step($, 'ag-1')

  expect(turns(w, 'exec')[0]).not.toContain('--timeout')
})

for (const bad of ['45m', '-5', '1.5', 'abc', '1e3', ' 60', '9223372037', '99999999999999999999']) {
  test(`MSGATE_AGENT_TIMEOUT=${JSON.stringify(bad)} fails the turn, naming the variable, and starts no run`, async ($, on) => {
    const w = rowWorld(on)
    w.env.set('MSGATE_AGENT_TIMEOUT', bad)
    await $.session.start(START)

    const out = await step($, 'ag-1')

    expect(delivered(out).startsWith(HANDOFF_FAILED)).toBe(true)
    expect(delivered(out)).toContain('MSGATE_AGENT_TIMEOUT is ' + JSON.stringify(bad))
    expect(delivered(out)).toContain('a whole number of seconds')
    expect(turns(w, 'exec')).toEqual([])
  })
}

test('a bad MSGATE_AGENT_TIMEOUT does not matter to a type backed with its own limit', async ($, on) => {
  const w = rowWorld(on, { timeout: 300 })
  w.env.set('MSGATE_AGENT_TIMEOUT', 'soon')
  await $.session.start(START)

  await step($, 'ag-1')

  expect(limitOf(turns(w, 'exec')[0]!)).toEqual(['--timeout', '300'])
})

test('an environment that cannot be read leaves the default limit and notes why', async ($, on) => {
  const w = rowWorld(on)
  w.envFails = true
  await $.session.start(START)

  await step($, 'ag-1')

  expect(limitOf(turns(w, 'exec')[0]!)).toEqual(DEFAULT_LIMIT)
  expect(w.logs.some((text) => text.includes('MSGATE_AGENT_TIMEOUT could not be read'))).toBe(true)
})

// backType stores the limit with the type.
const registry = (w: ReturnType<typeof world>) => w.state.get('backedTypes')?.value as Record<string, any> | undefined
const SECOND_OPINION = { type: 'second-opinion', command: 'exec', promptMode: 'free' }

test('a limit the call names is stored with the type, 0 included', async ($, on) => {
  const w = world(on, { backed: {} })
  await $.session.start(START)
  const msgate = msgateAs(w, 'msgate-agents')

  await msgate.backType({ ...SECOND_OPINION, timeout: 1800 })
  await msgate.backType({ ...SECOND_OPINION, type: 'adhoc', timeout: 0 })
  await msgate.backType({ ...SECOND_OPINION, type: 'longest', timeout: 9223372036 })

  expect(registry(w)).toEqual({
    'msgate-agents:second-opinion': { command: 'exec', promptMode: 'free', timeout: 1800 },
    'msgate-agents:adhoc': { command: 'exec', promptMode: 'free', timeout: 0 },
    'msgate-agents:longest': { command: 'exec', promptMode: 'free', timeout: 9223372036 },
  })
})

const REFUSED: [string, unknown, Record<string, unknown>?][] = [
  ['a negative limit', -1],
  ['a limit that is not whole', 1.5],
  ['a limit in text', '2700'],
  ['a limit past the safe integers', 2 ** 53],
  ['a limit longer than the engine takes', 9223372037],
  ['a limit that is not a number', NaN],
  ['a limit on a follow type', 60, { type: 'run', command: 'follow', promptMode: 'run-id' }],
]

for (const [name, timeout, base] of REFUSED) {
  test(`backType refuses ${name} as msgate:backType:timeout and stores nothing`, async ($, on) => {
    const w = world(on, { backed: {} })
    await $.session.start(START)

    const out = await msgateAs(w).backType({ ...(base ?? SECOND_OPINION), timeout })

    expect(out).toEqual({ deny: 'msgate:backType:timeout' })
    expect(registry(w)).toEqual({})
  })
}

// run passes an explicit limit only.
const ADMITTED = { conversation_id: 'conv-1', run_id: 'run-1', state: 'running' }

test('run passes the limit it names, on a new conversation and on the next turn of one', async ($, on) => {
  const w = world(on)
  w.respond = () => ok(JSON.stringify(ADMITTED))

  await msgateAs(w).run({ prompt: 'q', timeout: 900 })
  await msgateAs(w).run({ prompt: 'q2', conversation_id: 'conv-1', timeout: 60 })

  expect(w.runs.map((r) => r.argv.slice(-3))).toEqual([['--timeout', '900', '-'], ['--timeout', '60', '-']])
})

test('run with no limit passes none: the row default is for agent rows only', async ($, on) => {
  const w = world(on)
  w.respond = () => ok(JSON.stringify(ADMITTED))
  w.env.set('MSGATE_AGENT_TIMEOUT', '600')

  await msgateAs(w).run({ prompt: 'q' })

  expect(w.runs[0]!.argv).not.toContain('--timeout')
})

for (const [name, timeout] of [['0', 0], ['a negative limit', -5], ['a limit in text', '60'], ['a limit that is not whole', 2.5]] as [string, unknown][]) {
  test(`run refuses ${name} as msgate:run:timeout… and starts nothing`, async ($, on) => {
    const w = world(on)
    w.respond = () => ok(JSON.stringify(ADMITTED))

    const out: any = await msgateAs(w).run({ prompt: 'q', timeout })

    expect(out.deny).toBe('msgate:run:timeout must be a positive whole number of seconds')
    expect(w.runs).toEqual([])
  })
}
