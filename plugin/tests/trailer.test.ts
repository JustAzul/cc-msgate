import { expect, test } from 'claude-code/testing'
import { answerText } from '../hooks/subagent.js'

const RUN = { run_id: 'run-1', conversation_id: 'conv-1', state: 'done', outcome: 'ok', output_path: '/s/runs/run-1/output.md' }
const PLAIN_TRAILER = '[msgate run run-1 · conversation conv-1 · ok]'

const attempt = (provider: string, model: string | null, action: string, over: Record<string, unknown> = {}) =>
  ({ provider, model, effort: null, attempt: 1, action, class: action === 'done' ? '' : 'rate-limit', ...over })

test('a run with no fallback chain keeps the trailer it always had', async () => {
  expect(answerText(RUN, 'pong')).toBe('pong\n\n' + PLAIN_TRAILER)
})

test('a chain answered by its primary keeps the trailer it always had', async () => {
  const run = { ...RUN, provider: 'codex', attempts: [attempt('codex', 'gpt-a', 'done')] }

  expect(answerText(run, 'pong')).toBe('pong\n\n' + PLAIN_TRAILER)
})

test('a primary retried until it answered keeps the trailer it always had', async () => {
  const run = { ...RUN, provider: 'codex', attempts: [attempt('codex', 'gpt-a', 'retry', { class: 'other' }), attempt('codex', 'gpt-a', 'done', { attempt: 2 })] }

  expect(answerText(run, 'pong')).toBe('pong\n\n' + PLAIN_TRAILER)
})

test('an answer from a fallback names who answered and why the primary did not', async () => {
  const run = { ...RUN, provider: 'claude', attempts: [attempt('codex', 'gpt-6.2-sol', 'fallback'), attempt('claude', 'claude-haiku-5-5', 'done')] }

  expect(answerText(run, 'pong')).toBe('pong\n\n[msgate run run-1 · conversation conv-1 · ok · answered by claude/claude-haiku-5-5, fallback from codex/gpt-6.2-sol: rate-limit]')
})

test('a primary skipped as unavailable is named with why, and a candidate with no model by its provider', async () => {
  const run = {
    ...RUN, provider: 'claude',
    attempts: [attempt('codex', 'gpt-a', 'skip', { attempt: 0, class: 'unavailable', note: 'rate-limited' }), attempt('claude', null, 'done')],
  }

  expect(answerText(run, 'pong')).toBe('pong\n\n[msgate run run-1 · conversation conv-1 · ok · answered by claude, fallback from codex/gpt-a: skipped, rate-limited]')
})

test('a clean review from a fallback names who answered too', async () => {
  const run = { ...RUN, outcome: 'clean', provider: 'claude', attempts: [attempt('codex', 'gpt-a', 'fallback', { class: 'quota' }), attempt('claude', 'claude-opus-5-5', 'done')] }

  expect(answerText(run, '')).toBe('The run produced no output.\n\n[msgate run run-1 · conversation conv-1 · clean · answered by claude/claude-opus-5-5, fallback from codex/gpt-a: quota]')
})

test('a chain that failed on every candidate keeps the plain trailer: no one answered', async () => {
  const run = {
    ...RUN, state: 'failed', outcome: 'error', provider: 'claude', error_excerpt: 'codex/gpt-a: rate-limit; claude: quota — out of credits',
    attempts: [attempt('codex', 'gpt-a', 'fallback'), attempt('claude', null, 'stop', { class: 'quota' })],
  }

  expect(answerText(run, '')).toBe('msgate run run-1 ended error: codex/gpt-a: rate-limit; claude: quota — out of credits\n\n[msgate run run-1 · conversation conv-1 · error]')
})

test('attempts that are not a list leave the plain trailer', async () => {
  expect(answerText({ ...RUN, attempts: 'garbage' }, 'pong')).toBe('pong\n\n' + PLAIN_TRAILER)
  expect(answerText({ ...RUN, attempts: [null, 7] }, 'pong')).toBe('pong\n\n' + PLAIN_TRAILER)
})
