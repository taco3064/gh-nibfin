import { describe, expect, it } from 'vitest'

import type { LiveRunners } from '@/worker/messages'
import { capacityCounts, runnerCards } from './runners'

const runners: LiveRunners = {
  online: 2,
  total: 3,
  slots: [
    { provider: 'claude', total: 3, busy: 1 },
    { provider: 'codex', total: 1, busy: 1 },
  ],
  queued: 4,
  running: 2,
}

describe('runnerCards', () => {
  it('gives one card per online slot, busy first, labelled by place', () => {
    const cards = runnerCards(runners)
    expect(cards.map((c) => [c.label, c.state, c.provider])).toEqual([
      ['Runner 1', 'busy', 'claude'],
      ['Runner 2', 'busy', 'codex'],
      ['Runner 3', 'idle', 'claude'],
      ['Runner 4', 'idle', 'claude'],
    ])
    expect(new Set(cards.map((c) => c.key)).size).toBe(4)
  })

  it('never counts more busy slots than there are', () => {
    expect(runnerCards({ ...runners, slots: [{ provider: 'claude', total: 1, busy: 5 }] }).map((c) => c.state)).toEqual(['busy'])
    expect(runnerCards({ ...runners, slots: [] })).toEqual([])
  })

  it('counts the states and the offline hosts', () => {
    const cards = runnerCards(runners)
    expect(capacityCounts(runners, cards)).toEqual({ total: 4, busy: 2, idle: 2, offlineHosts: 1 })
    expect(capacityCounts({ ...runners, online: 5 }, cards).offlineHosts).toBe(0)
  })
})
