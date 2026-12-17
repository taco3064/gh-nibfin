import { describe, expect, it } from 'vitest'

import type { LiveRunners } from '@/worker/messages'
import { capacityCounts, runnerCards } from './runners'

const runners: LiveRunners = {
  online: 2,
  total: 3,
  slots: [
    { provider: 'claude', total: 3, busy: 1 },
    { provider: 'second', total: 1, busy: 1 },
  ],
  queued: 4,
  running: 2,
}

describe('runnerCards', () => {
  it('gives one card per online slot, busy first, labelled by place', () => {
    const cards = runnerCards(runners)
    expect(cards.map((c) => [c.label, c.state, c.provider])).toEqual([
      ['Job 1', 'busy', 'claude'],
      ['Job 2', 'busy', 'second'],
      ['Job 3', 'idle', 'claude'],
      ['Job 4', 'idle', 'claude'],
    ])
    expect(new Set(cards.map((c) => c.key)).size).toBe(4)
  })

  it('never counts more busy slots than there are', () => {
    expect(runnerCards({ ...runners, slots: [{ provider: 'claude', total: 1, busy: 5 }] }).map((c) => c.state)).toEqual(['busy'])
    expect(runnerCards({ ...runners, slots: [] })).toEqual([])
  })

  it("gives each provider's jobs, in order, to its busy cards only", () => {
    const job = (provider: string, issue: number) => ({ provider, repo: 'acme/core', issue, stage: 'deliver' })
    const jobs = [job('second', 1), job('claude', 2), job('claude', 3), job('other', 4)]
    const withJobs = { ...runners, slots: [{ provider: 'claude', total: 3, busy: 1 }, { provider: 'second', total: 2, busy: 2 }], jobs }
    const cards = runnerCards(withJobs)
    expect(cards.map((c) => [c.provider, c.state, c.job?.issue])).toEqual([
      ['claude', 'busy', 2],
      ['second', 'busy', 1],
      ['second', 'busy', undefined],
      ['claude', 'idle', undefined],
      ['claude', 'idle', undefined],
    ])
    expect(capacityCounts(withJobs, cards)).toMatchObject({ total: 5, busy: 3, idle: 2 })
    expect(runnerCards(runners).every((c) => c.job === undefined)).toBe(true)
    expect(runnerCards({ ...runners, jobs: [] }).every((c) => c.job === undefined)).toBe(true)
  })

  it('gives one card per shared job, however many providers repeat the count', () => {
    const job = (provider: string, issue: number) => ({ provider, repo: 'acme/core', issue, stage: 'deliver' })
    const slots = [
      { provider: 'claude', total: 5, busy: 1 },
      { provider: 'second', total: 5, busy: 1 },
    ]
    const shared = { ...runners, slots, shared: { total: 5, busy: 3 }, jobs: [job('second', 1), job('claude', 2)] }
    const cards = runnerCards(shared)
    expect(cards.map((c) => [c.label, c.state, c.provider, c.job?.issue])).toEqual([
      ['Job 1', 'busy', 'second', 1],
      ['Job 2', 'busy', 'claude', 2],
      ['Job 3', 'busy', undefined, undefined],
      ['Job 4', 'idle', undefined, undefined],
      ['Job 5', 'idle', undefined, undefined],
    ])
    expect(capacityCounts(shared, cards)).toMatchObject({ total: 5, busy: 3, idle: 2 })
    expect(runnerCards({ ...shared, shared: { total: 1, busy: 2 } }).map((c) => c.state)).toEqual(['busy'])
    expect(runnerCards({ ...shared, shared: { total: 0, busy: 0 } })).toEqual([])
  })

  it('counts the states and the offline hosts', () => {
    const cards = runnerCards(runners)
    expect(capacityCounts(runners, cards)).toEqual({ total: 4, busy: 2, idle: 2, offlineHosts: 1 })
    expect(capacityCounts({ ...runners, online: 5 }, cards).offlineHosts).toBe(0)
  })
})
