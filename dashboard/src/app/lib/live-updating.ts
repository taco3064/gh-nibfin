// Whether the page is getting current data for a new connection. The Worker
// checks GitHub only while a page is connected, so the first page after a
// quiet time gets old stored data and waits for the first check. The Worker
// greets a connection with the stored status and then the stored snapshot, so
// a checked or error after the first snapshot answers that check.

import { freshness } from '@/lib/shell'

import type { LiveEvent } from '@/worker/messages'
import type { LiveFeedState } from './live-feed'

// checkLimitMs is how long after a socket opens the page waits for the answer:
// one 30 s check interval and the check itself, with margin.
export const checkLimitMs = 60_000

// isOld tells whether the data the page holds, or is about to get, is stale at
// now: judged by the last good check, or else by the last data change.
function isOld(state: LiveFeedState, now: number): boolean {
  const at = state.checkedAt ?? state.changedAt
  return at !== undefined && freshness(Date.parse(at), now).stale
}

// socketOpened starts waiting for the greeting of a new socket.
export function socketOpened(state: LiveFeedState, now: number): LiveFeedState {
  return { ...state, part: 'greeting', updating: isOld(state, now) }
}

// checkEnded stops waiting: the check answered, the socket closed or the time
// limit passed.
export function checkEnded(state: LiveFeedState): LiveFeedState {
  return { ...state, part: undefined, updating: false }
}

// messageApplied follows the wait through event, which state already holds.
export function messageApplied(state: LiveFeedState, event: LiveEvent | undefined, now: number): LiveFeedState {
  if (!event || state.part === undefined) return state
  if (state.part === 'check') return event.event === 'snapshot' ? state : checkEnded(state)
  if (event.event === 'snapshot') return { ...state, part: 'check', updating: isOld(state, now) }
  // A stored status never ends the wait: a recent one can come before the
  // snapshot that replaces old data the page kept.
  return { ...state, updating: state.updating || isOld(state, now) }
}
