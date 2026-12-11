import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import type { HostState, NibfinHostReport, PersonView as PersonData } from '@/lib/status'

import { PersonView } from './person-view'

const url = 'https://github.com/acme/web/issues/42'
const nibfinHost: NibfinHostReport = {
  installed: true,
  service: 'active',
  link: { state: 'connected' },
  shared: { total: 2, busy: 1 },
  slots: [{ provider: 'claude', total: 2, busy: 1 }],
  jobs: [{ id: '0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11', repo: 'acme/web', issue: 42, stage: 'deliver', provider: 'claude', state: 'running', startedAt: '2026-12-01T10:05:00Z' }],
}

const view = (host: HostState, nh?: NibfinHostReport): PersonData => ({
  nibfin: { path: 'worker', source: host === 'present' ? 'host' : 'gist', host, ...(host === 'unknown' ? { hostError: { code: 'machine_stopped', message: 'm is stopped' } } : {}) },
  host: { host: {}, memory: { totalKB: 8 * 1024 * 1024, availableKB: 2 * 1024 * 1024 }, providers: [], ...(nh ? { nibfinHost: nh } : {}) },
  latestImage: {},
  githubHost: 'github.com',
  user: 'octo',
  repos: [
    {
      repo: 'acme/web',
      permission: 'WRITE',
      issues: [{ number: 42, title: 'Add CSV export', url, labels: ['scope', 'shaped'], pause: false, pending: false, createdAt: '2026-11-01T00:00:00Z', jobs: [] }],
    },
  ],
  truncated: false,
  nibfinRepos: [],
})

const render = (data: PersonData) => renderToStaticMarkup(<PersonView data={data} onChanged={() => {}} onShowStation={() => {}} />)

describe('PersonView', () => {
  it('counts this host nibfin-host slots and memory, and lists each repository with its Issues', () => {
    const html = render(view('present', nibfinHost))
    expect(html).toContain('data-slot="station-counts"')
    expect(html).toContain('data-slot="memory-used"')
    expect(html).toContain('6.0 GiB')
    expect(html).toContain('data-repo="acme/web"')
    expect(html).toContain(`data-issue="${url}"`)
    expect(html).not.toContain('data-image=')
  })

  it('offers the Station view without nibfin-host', () => {
    const html = render(view('absent'))
    expect(html).toContain('data-state="no-station"')
    expect(html).toContain('data-action="show-station"')
  })

  it('never calls a host that could not be read one without a station', () => {
    const html = render(view('unknown'))
    expect(html).toContain('data-state="unknown"')
    expect(html).toContain('machine_stopped')
    expect(html).not.toContain('data-state="no-station"')
  })
})
