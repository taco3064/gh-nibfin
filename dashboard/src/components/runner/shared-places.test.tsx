import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { SummaryTiles } from '@/components/person/summary-tiles'
import { DataSourceContext } from '@/lib/data-source'
import { sharesStationPlaces, stationJobs } from '@/lib/nibfin'
import type { HostJob, NibfinHostReport, PersonView, WorkerHost, WorkerJob } from '@/lib/status'
import { fakeSource, text } from '@/lib/testing'

import { WorkerSections } from './worker-sections'

const waiting = (stage: string): HostJob => ({ id: stage, repo: 'o/r', issue: 7, stage, state: 'waiting', startedAt: '2026-12-01T10:05:00Z' })
const nh: NibfinHostReport = {
  installed: true,
  service: 'active',
  name: 'box',
  link: { state: 'connected' },
  shared: { total: 4, busy: 3 },
  slots: [{ provider: 'claude', total: 4, busy: 3 }],
  jobs: [],
  waitingJobs: [waiting('deliver'), waiting('route')],
}
const host = (over: Partial<WorkerHost> = {}): WorkerHost => ({ name: 'box', login: 'Octo', online: true, slots: {}, busy: 3, jobLimit: 5, sharesPlaces: true, ...over })
const job: WorkerJob = { repo: 'o/r', issue: 7, stage: 'deliver', state: 'queued', waiting: 'STATION_FULL', station: 'box' }

function view(hosts: WorkerHost[], source: 'host' | 'gist' = 'host'): PersonView {
  return {
    user: 'octo',
    nibfin: {
      path: 'worker',
      source,
      host: 'present',
      workers: [
        {
          url: 'https://w',
          owner: 'acme',
          queue: { queued: 1, running: 3, hostsOnline: 1, hostsTotal: 1, sharedStations: [{ name: 'box', shared: { total: 4, busy: 3 }, jobLimit: 5 }] },
          hosts,
          jobs: [job],
          repos: [],
        },
      ],
    },
    host: { host: { describe: 'm', running: true }, memory: { totalKB: 0, availableKB: 0 }, providers: [], nibfinHost: nh },
    latestImage: {},
    githubHost: 'github.com',
    repos: [],
    truncated: false,
    nibfinRepos: [],
  }
}

describe('sharesStationPlaces', () => {
  it('takes the online shared station of this name that is the user’s own', () => {
    expect(sharesStationPlaces(view([host()]))).toBe(true)
    expect(sharesStationPlaces(view([host({ login: undefined })]))).toBe(true)
    for (const other of [host({ login: 'hubot' }), host({ online: false }), host({ sharesPlaces: false }), host({ sharesPlaces: undefined }), host({ name: 'other' })]) {
      expect(sharesStationPlaces(view([other]))).toBe(false)
    }
    expect(sharesStationPlaces(view([host()], 'gist'))).toBe(false)
  })
})

describe('the Station view of a shared station', () => {
  const render = (v: PersonView) => text(renderToStaticMarkup(<WorkerSections data={v} has={() => true} open={() => {}} />))

  it('counts the waiting agent jobs apart from the busy ones', () => {
    expect(stationJobs(nh)).toMatchObject({ busy: 3, waiting: 1, jobs: [] })
    const out = render(view([host()]))
    expect(out).toContain('3 busy of 4')
    expect(out).toContain('1 job waits for a free place')
  })

  it('says the places are shared, with the limit of the whole station and the waiting job’s station', () => {
    const out = render(view([host()]))
    expect(out).toContain('Places shared with another account.')
    expect(out).toContain('3 busy of 4 for this account')
    expect(out).toContain('Job limit of the whole station: 5.')
    expect(out).toContain('Waits for a free place on this station')
    expect(out).not.toContain('box · online')
  })

  it('says so on the Station tile of the Person view', () => {
    const tile = (v: PersonView) =>
      text(
        renderToStaticMarkup(
          <DataSourceContext value={fakeSource()}>
            <SummaryTiles data={v} filter={null} onFilter={() => {}} />
          </DataSourceContext>,
        ),
      )
    expect(tile(view([host()]))).toContain('Places shared with another account.')
    expect(tile(view([host({ sharesPlaces: false })]))).not.toContain('shared with another account')
  })
})
