import { describe, expect, it } from 'vitest'

import type { Command } from './operation'
import { clock, elapsed, freeFraction, gib, hourTicks, providerPreset, slotIssueView } from './runner'

describe('gib', () => {
  it('shows one decimal', () => {
    expect(gib(16_303_136)).toBe('15.5 GiB')
    expect(gib(0)).toBe('0.0 GiB')
  })
})

describe('providerPreset', () => {
  const cmd = (args: Command['args'], flags: Command['flags'] = []): Command => ({ path: 'p', api: 'p', short: '', long: '', args, flags })
  it('fills the first field allowing the provider', () => {
    const c = cmd([{ name: 'provider', required: true, repeatable: false, allowed: ['claude', 'codex'], param: 'provider' }])
    expect(providerPreset(c, 'codex')).toEqual({ provider: 'codex' })
  })
  it('is empty without a matching field', () => {
    expect(providerPreset(cmd([{ name: 'name', required: true, repeatable: false, param: 'name' }]), 'codex')).toEqual({})
    expect(providerPreset(cmd([{ name: 'provider', required: true, repeatable: false, allowed: ['claude'], param: 'provider' }]), 'codex')).toEqual({})
  })
})

describe('elapsed', () => {
  const now = Date.parse('2026-11-26T12:00:00Z')
  it('shows hours and minutes', () => expect(elapsed('2026-11-26T10:55:00Z', now)).toBe('1h 05m'))
  it('shows minutes', () => expect(elapsed('2026-11-26T11:57:00Z', now)).toBe('3m'))
  it('shows under a minute', () => expect(elapsed('2026-11-26T11:59:30Z', now)).toBe('<1m'))
  it('is empty without a start', () => {
    expect(elapsed(undefined, now)).toBe('')
    expect(elapsed('nope', now)).toBe('')
  })
})

describe('hourTicks', () => {
  it('marks whole hours divisible by the step, inside the window', () => {
    const ticks = hourTicks('2026-11-25T12:30:00Z', '2026-11-26T12:30:00Z')
    expect(ticks).toHaveLength(4)
    for (const t of ticks) {
      expect(new Date(t.at).getHours() % 6).toBe(0)
      expect(new Date(t.at).getMinutes()).toBe(0)
      expect(t.x).toBeGreaterThan(0)
      expect(t.x).toBeLessThanOrEqual(1)
    }
  })
})

describe('clock', () => {
  it('shows 24-hour time', () => expect(clock(new Date(2026, 10, 26, 15, 4).getTime())).toBe('15:04'))
})

describe('freeFraction', () => {
  it('is the free share', () => expect(freeFraction({ totalKB: 16_000_000, availableKB: 4_000_000 })).toBe(0.25))
  it('is bounded', () => expect(freeFraction({ totalKB: 10, availableKB: 20 })).toBe(1))
  it('is null without a total', () => expect(freeFraction({ totalKB: 0, availableKB: 0 })).toBeNull())
})

describe('slotIssueView', () => {
  const job = { id: 'j1', repo: 'acme/web', issue: 42, stage: 'deliver', state: 'running', startedAt: '2026-12-01T10:05:00Z' }
  const issue = { number: 42, title: 'Fix it', url: 'https://github.com/acme/web/issues/42', labels: [], pause: false, pending: false, createdAt: '2026-12-01T00:00:00Z' }
  const data = (over: Record<string, unknown> = {}) =>
    ({ repo: 'github.com/acme/web', issues: [issue], permission: 'WRITE', host: {}, latestImage: {}, nibfinRepos: [], ...over }) as never
  const none = new Set<string>()

  it('has no Issue for a job without one', () => {
    expect(slotIssueView({ ...job, issue: undefined }, { loading: none, reading: false }).kind).toBe('none')
  })

  it('is reading without data or while the Issues load', () => {
    expect(slotIssueView(job, { loading: none, reading: true }).kind).toBe('reading')
    expect(slotIssueView(job, { data: data(), loading: new Set(['issues']), reading: true }).kind).toBe('reading')
  })

  it('fails with the read error or the Issues error', () => {
    const e = { code: 'gh_failed', message: 'boom' }
    expect(slotIssueView(job, { loading: none, reading: false, readError: e })).toEqual({ kind: 'failed', error: e })
    expect(slotIssueView(job, { data: data({ issues: null, issuesError: e }), loading: none, reading: false })).toEqual({ kind: 'failed', error: e })
  })

  it('is missing when the Issue is not among the open Issues', () => {
    expect(slotIssueView(job, { data: data({ issues: [] }), loading: none, reading: false }).kind).toBe('missing')
    expect(slotIssueView(job, { data: data({ issues: null }), loading: none, reading: false }).kind).toBe('missing')
  })

  it('finds the Issue with the OWNER/REPO form and the access', () => {
    const v = slotIssueView(job, { data: data(), loading: none, reading: false })
    expect(v).toEqual({ kind: 'found', issue, repo: 'acme/web', access: { permission: 'WRITE' } })
  })

  it('keeps the found Issue when a refresh fails', () => {
    const v = slotIssueView(job, { data: data(), loading: none, reading: false, readError: { code: 'x', message: 'y' } })
    expect(v.kind).toBe('found')
  })
})
