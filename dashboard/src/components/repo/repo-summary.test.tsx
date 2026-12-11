import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { LoadingContext } from '@/lib/loading-context'
import { ReadOnlyContext, type RepoViewData } from '@/lib/repo-source'

import { RepoPicker } from './repo-picker'
import { RepoSummary } from './repo-summary'

const read: RepoViewData = {
  repo: 'github.com/acme/web',
  issues: [],
  nibfin: { path: 'worker', source: 'host', host: 'present', workers: [] },
  host: { host: {}, memory: { totalKB: 0, availableKB: 0 }, providers: [], nibfinHost: { installed: true, service: 'active', image: 'img@sha256:a', link: { state: 'connected' }, slots: [], jobs: [] } },
  latestImage: { ref: 'img@sha256:a' },
  registered: true,
  registration: { repo: 'acme/web', by: 'octo', worker: 'https://nibfin-42.octo.workers.dev' },
  lastJob: { repo: 'acme/web', issue: 7, stage: 'deliver', host: 'box', startedAt: '2026-12-01T01:00:00Z', endedAt: '2026-12-01T02:00:00Z', result: 'success' },
}

function render(data: RepoViewData, { loading = new Set<string>(), readOnly = false } = {}): string {
  return renderToStaticMarkup(
    <ReadOnlyContext value={readOnly}>
      <LoadingContext value={loading}>
        <RepoSummary data={data} onFinished={() => {}} />
      </LoadingContext>
    </ReadOnlyContext>,
  )
}

const lights = ['data-slot="nibfin-run"', 'data-slot="image"', 'data-slot="worker"']

describe('RepoSummary', () => {
  it('shows the registration, the three lights and init for the Dashboard read', () => {
    const html = render(read)
    for (const light of lights) expect(html).toContain(light)
    expect(html).toContain('data-registered="yes"')
    expect(html).toContain('The latest job succeeded')
    expect(html).toContain('Latest image')
    expect(html).toContain('data-action="init"')
    expect(html).not.toContain('data-action="upgrade"')
  })

  it('shows a loading state for each light still being read', () => {
    const html = render(read, { loading: new Set(['host', 'nibfin', 'lastJob', 'registered']) })
    for (const key of ['lastJob', 'host', 'worker', 'registered']) expect(html).toContain(`data-loading="${key}"`)
    expect(html).toContain('data-loading="summary"')
  })

  it('shows only the repository link for public live data, which says nothing of the Worker read', () => {
    const html = render({ repo: 'github.com/acme/web', issues: [] }, { readOnly: true })
    expect(html).toContain('href="https://github.com/acme/web"')
    expect(html).not.toContain('data-slot="health"')
    expect(html).not.toContain('data-action=')
  })
})

describe('RepoPicker', () => {
  it('lists each repository with its visibility and permission, and manual entry', () => {
    const html = renderToStaticMarkup(
      <RepoPicker
        source={{ host: 'github.com', repos: [{ repo: 'acme/web', url: 'https://github.com/acme/web', visibility: 'PRIVATE', permission: 'ADMIN' }] }}
        listReading={false}
        onOpen={() => {}}
      />,
    )
    expect(html).toContain('data-repo-entry="acme/web"')
    expect(html).toContain('>private<')
    expect(html).toContain('>admin<')
    expect(html).toContain('data-slot="manual-entry"')
  })
    // No form: a sandboxed frame without allow-forms blocks submission.
    const entry = html.slice(html.indexOf('data-slot="manual-entry"'))
    expect(entry).not.toContain('<form')
    expect(entry).toMatch(/<button[^>]*type="button"[^>]*data-action="open-repo"|<button[^>]*data-action="open-repo"[^>]*type="button"/)
  })
})
