import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import type { HostState, PersonView } from '@/lib/status'

import { RunnerView } from './runner-view'

const view = (host: HostState): PersonView => ({
  nibfin: { path: 'worker', source: 'gist', host, workers: [] },
  host: { host: { describe: 'fake' }, memory: { totalKB: 0, availableKB: 0 }, providers: [] },
  latestImage: {},
  githubHost: 'github.com',
  repos: [],
  truncated: false,
  nibfinRepos: [],
})

describe('RunnerView', () => {
  it('leads with the setup guide without a Runner and keeps the host below', () => {
    const html = renderToStaticMarkup(<RunnerView data={view('absent')} />)
    expect(html).toContain('data-guide="no-runner"')
    expect(html).toContain('gh nibfin setup')
    expect(html).toContain('data-card="host"')
    expect(html).toContain('data-card="setup"')
  })

  it('shows no guide for a host that could not be read', () => {
    const html = renderToStaticMarkup(<RunnerView data={view('unknown')} />)
    expect(html).not.toContain('data-guide="no-runner"')
    expect(html).toContain('data-note="host-unknown"')
  })
})
