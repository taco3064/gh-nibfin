import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { RepoSummary } from '@/components/repo/repo-summary'
import { SummaryTiles } from '@/components/person/summary-tiles'
import { WorkerSections } from '@/components/runner/worker-sections'
import { JobLogDialog } from '@/components/runner/job-log-dialog'
import { DataSourceContext, type DataSource } from '@/lib/data-source'
import { ReadOnlyContext, type RepoViewData } from '@/lib/repo-source'
import type { PersonView } from '@/lib/status'
import { fakeSource } from '@/lib/testing'

const person: PersonView = {
  host: { host: {}, memory: { totalKB: 8, availableKB: 4 }, providers: [{ provider: 'claude', loggedIn: true }] },
  latestImage: {},
  githubHost: 'github.com',
  repos: [],
  truncated: false,
  nibfinRepos: null,
  nibfin: {
    path: 'worker',
    source: 'host',
    host: 'absent',
    workers: [
      {
        url: 'https://w',
        owner: 'octo',
        queue: { queued: 1, running: 0, hostsOnline: 1, hostsTotal: 2 },
        records: [{ repo: 'o/r', issue: 7, stage: 'deliver', host: 'box', startedAt: '2026-12-01T01:00:00Z', endedAt: '2026-12-01T02:00:00Z', result: 'success' }],
        repos: null,
      },
    ],
  },
}

const repo: RepoViewData = { repo: 'github.com/o/r', issues: [], host: person.host, latestImage: {}, nibfin: { path: 'worker', host: 'absent', workers: [] } }

const withSource = (source: DataSource, node: React.ReactNode) => renderToStaticMarkup(<DataSourceContext value={source}>{node}</DataSourceContext>)
const local = fakeSource()
const remote = fakeSource({ localData: false })

describe('a source without local data (Proposal R14.17)', () => {
  const tiles = <SummaryTiles data={person} needsYouOnly={false} onNeedsYouOnly={() => {}} />

  it('hides the station tile and its memory', () => {
    expect(withSource(local, tiles)).toContain('data-tile="station"')
    expect(withSource(remote, tiles)).not.toContain('data-tile="station"')
    expect(withSource(remote, tiles)).not.toContain('memory-used')
  })

  it('hides the host card, providers, upgrade and the chart, and lists the Worker records', () => {
    const body = <WorkerSections data={person} has={() => false} />
    const l = withSource(local, body)
    const r = withSource(remote, body)
    expect(l).toContain('data-card="upgrade"')
    for (const gone of ['data-card="upgrade"', 'data-slot="nibfin-host"', 'claude']) expect(r).not.toContain(gone)
    expect(r).toContain('data-card="worker"')
    expect(r).toContain('data-slot="records"')
    expect(r).toContain('deliver')
  })

  it('hides the image light and keeps the others', () => {
    const body = (
      <ReadOnlyContext value={false}>
        <RepoSummary data={repo} onFinished={() => {}} />
      </ReadOnlyContext>
    )
    expect(withSource(local, body)).toContain('data-slot="image"')
    const r = withSource(remote, body)
    expect(r).not.toContain('data-slot="image"')
    expect(r).toContain('data-slot="nibfin-run"')
    expect(r).toContain('data-slot="worker"')
  })

  it('offers no job log without jobLog', () => {
    const dialog = <JobLogDialog id="j" title="t" />
    expect(withSource(local, dialog)).toContain('data-action="open-log"')
    expect(withSource(fakeSource({ jobLog: undefined }), dialog)).toBe('')
  })
})
