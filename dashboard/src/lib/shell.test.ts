import { describe, expect, it } from 'vitest'

import { freshness, landingView, staleAfterMs } from '@/lib/shell'
import type { HostState, NibfinHostReport, PersonView } from '@/lib/status'

const nibfinHost = (total: number): NibfinHostReport => ({ installed: true, service: 'active', ...(total > 0 ? { shared: { total, busy: 0 } } : {}), slots: [{ provider: 'claude', total, busy: 0 }], jobs: [] })

const view = (host: HostState, nh?: NibfinHostReport): PersonView => ({
  nibfin: { path: 'worker', source: host === 'present' ? 'host' : 'gist', host },
  host: { host: {}, memory: { totalKB: 0, availableKB: 0 }, providers: [], ...(nh ? { nibfinHost: nh } : {}) },
  latestImage: {},
  githubHost: 'github.com',
  repos: [],
  truncated: false,
  nibfinRepos: [],
})

describe('landingView', () => {
  it('opens the station view without nibfin-host or without a job', () => {
    expect(landingView(view('absent'))).toBe('station')
    expect(landingView(view('present', nibfinHost(0)))).toBe('station')
  })
  it('opens the person view with a job, or when the host could not be read', () => {
    expect(landingView(view('present', nibfinHost(1)))).toBe('person')
    expect(landingView(view('unknown'))).toBe('person')
  })
})

describe('freshness', () => {
  it('is current until five minutes have passed', () => {
    expect(freshness(1000, 1000)).toEqual({ stale: false, staleAt: 1000 + staleAfterMs })
    expect(freshness(1000, 1000 + staleAfterMs - 1).stale).toBe(false)
    expect(freshness(1000, 1000 + staleAfterMs).stale).toBe(true)
    expect(staleAfterMs).toBe(300_000)
  })
})
