import { describe, expect, it } from 'vitest'

import type { LiveData, LiveEvent } from '@/worker/messages'
import { initialFeed, parseEvent, reduceLive, type LiveFeedState } from './live-feed'
import { checkEnded, messageApplied, socketOpened } from './live-updating'

const data: LiveData = {
  repos: [],
  summary: { since: '2026-11-21T00:00:00+08:00', created: 3, delivered: 1 },
  runners: { online: 0, total: 0, slots: [], queued: 0, running: 0 },
}

const now = Date.parse('2026-12-31T12:00:00Z')
const ago = (minutes: number) => new Date(now - minutes * 60_000).toISOString()
const old = ago(60)
const recent = ago(1)

const snapshot = (at: string): LiveEvent => ({ event: 'snapshot', at, result: data })
const checked = (at: string): LiveEvent => ({ event: 'checked', at })
const failure = (message: string): LiveEvent => ({ event: 'error', source: 'github', error: { code: 'github_api_failed', message } })

const receive = (s: LiveFeedState, m: string) => messageApplied(reduceLive(s, m), parseEvent(m), now)
const open = (s: LiveFeedState = initialFeed) => socketOpened({ ...s, connection: 'open' }, now)

// steps gives the part and updating after each message.
function steps(state: LiveFeedState, ...events: LiveEvent[]) {
  const seen = events.map((e) => {
    state = receive(state, JSON.stringify(e))
    return [state.part, state.updating]
  })
  return { seen, state }
}

const over = [undefined, false]
const kept: LiveFeedState = { ...initialFeed, data, changedAt: old, checkedAt: old }

describe('the first check of a connection', () => {
  it('starts off on a first visit', () => {
    expect(open()).toMatchObject({ part: 'greeting', updating: false })
  })

  it('is updating from an old stored checked, before any data, until the answer', () => {
    const { seen } = steps(open(), checked(old), snapshot(old), checked(recent))
    expect(seen).toEqual([['greeting', true], ['check', true], over])
  })

  it.each(['a', 'c'])('ends at the first error of the answer, after stored errors: %s', (answer) => {
    // Without a good check time the age is that of the last data change.
    const { seen } = steps(open(), failure('a'), failure('b'), snapshot(old), failure(answer), failure('b'))
    expect(seen).toEqual([['greeting', false], ['greeting', false], ['check', true], over, over])
  })

  it('is not ended by a resent snapshot', () => {
    const { seen } = steps(open(), checked(old), snapshot(old), snapshot(recent), checked(recent))
    expect(seen).toEqual([['greeting', true], ['check', true], ['check', true], over])
  })

  it('stays on after a recent stored checked until the snapshot replaces old kept data', () => {
    expect(open(kept).updating).toBe(true)
    const { seen } = steps(open(kept), checked(recent), snapshot(recent), checked(recent))
    expect(seen).toEqual([['greeting', true], ['check', false], over])
  })

  it('stays off with recent data, also when the answer is a failure', () => {
    const { seen } = steps(open(), checked(recent), snapshot(recent), failure('a'))
    expect(seen).toEqual([['greeting', false], ['check', false], over])
  })

  it('takes 5 minutes as old', () => {
    expect(steps(open(), checked(ago(5))).state.updating).toBe(true)
    expect(steps(open(), checked(ago(4.9))).state.updating).toBe(false)
  })

  it('changes nothing on a malformed or unknown message', () => {
    const s = steps(open(), checked(old)).state
    expect(receive(s, '{')).toBe(s)
    expect(receive(s, JSON.stringify({ event: 'issue' }))).toBe(s)
  })

  it('stays over after a close or the time limit, until a socket opens again', () => {
    const ended = checkEnded(steps(open(), checked(old), snapshot(old)).state)
    expect(ended).toMatchObject({ part: undefined, updating: false, data, checkedAt: old })
    const { seen, state } = steps(ended, checked(old), snapshot(old))
    expect(seen).toEqual([over, over])
    expect(open(state).updating).toBe(true)
  })
})
