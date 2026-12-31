// The connections and the alarm loop of the one Durable Object. It knows
// the runtime only through Store, so tests pass fakes.

import { publicData } from './build'
import type { GitHub } from './github'
import type { OwnerReader } from './owner'
import type { ApiError, LiveEvent } from './messages'
import { check, minInterval, type CheckResult } from './poller'
import { currentErrors, initialState, loadedState, type Apps, type State } from './state'

export interface Socket {
  send(message: string): void
  close(code?: number, reason?: string): void
}

export interface Store {
  load(): Promise<State | undefined>
  save(state: State): Promise<void>
  sockets(): Socket[]
  getAlarm(): Promise<number | null>
  setAlarm(ms: number): Promise<void>
}

export interface HubDeps {
  store: Store
  github: () => GitHub // a new client, with a new request budget, per check
  owner: OwnerReader // reads the Owner's Nibfin Worker once per check
  apps: Apps | null // the two App slugs, null when not configured
  now: () => number
}

const iso = (ms: number) => new Date(ms).toISOString()

function send(socket: Socket, events: LiveEvent[]): void {
  try {
    for (const e of events) socket.send(JSON.stringify(e))
  } catch {
    try {
      socket.close(1011, 'send failed')
    } catch {
      // The socket is already gone.
    }
  }
}

function broadcast(store: Store, events: LiveEvent[]): void {
  if (events.length === 0) return
  for (const socket of store.sockets()) send(socket, events)
}

function snapshot(state: State): LiveEvent[] {
  return state.data && state.at !== null ? [{ event: 'snapshot', at: iso(state.at), result: publicData(state.data) }] : []
}

function errorEvents(errors: ApiError[]): LiveEvent[] {
  return errors.map((error) => ({ event: 'error', source: 'github', error }))
}

export function createHub({ store, github, owner, apps, now }: HubDeps) {
  return {
    // connect greets a newly accepted socket with checked with the last good
    // time or the current errors, then the stored snapshot, and starts polling
    // when it was stopped. The order is part of the contract with the page: a
    // checked or error before the first snapshot is stored status, one after it
    // answers a check. Each event is a message of its own, so the status also
    // tells the page how old the data is before the data arrives.
    async connect(socket: Socket): Promise<void> {
      const stored = await store.load()
      const state = stored ? loadedState(stored) : undefined
      if (state) {
        const errors = currentErrors(state)
        const status: LiveEvent[] = errors.length > 0 ? errorEvents(errors) : state.okAt !== null ? [{ event: 'checked', at: iso(state.okAt) }] : []
        send(socket, [...status, ...snapshot(state)])
      }
      if ((await store.getAlarm()) === null) await store.setAlarm(now())
    },

    // alarm runs one check while any page is connected and pushes what
    // changed. The next alarm is set before GitHub is called, so neither a
    // failure nor an exception ends the polling.
    async alarm(): Promise<void> {
      const stored = await store.load()
      let state = stored ? loadedState(stored) : initialState()
      if (state.seq > state.sentSeq) {
        broadcast(store, snapshot(state))
        state.sentSeq = state.seq
        await store.save(state)
      }
      if (store.sockets().length === 0) return
      const start = now()
      await store.setAlarm(start + minInterval)

      let result: CheckResult
      try {
        result = await check(state, github(), start, owner, apps)
      } catch (e) {
        const error: ApiError = { code: 'github_api_failed', message: `the check failed: ${e instanceof Error ? e.message : String(e)}` }
        result = { state, changed: false, errors: [error] }
      }
      const prevOk = state.okAt
      state = result.state
      await store.save(state)

      const events: LiveEvent[] = result.changed ? snapshot(state) : []
      if (result.errors.length > 0) events.push(...errorEvents(result.errors))
      else if (state.okAt !== null && (prevOk === null || state.okAt > prevOk)) events.push({ event: 'checked', at: iso(state.okAt) })
      broadcast(store, events)
      if (state.sentSeq !== state.seq) {
        state.sentSeq = state.seq
        await store.save(state)
      }
    },
  }
}
