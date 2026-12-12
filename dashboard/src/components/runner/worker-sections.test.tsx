import { isValidElement, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { tones } from '@/components/issue/tones'
import { DataSourceContext } from '@/lib/data-source'
import type { NibfinHostReport, NibfinReport, PersonView } from '@/lib/status'
import { fakeSource } from '@/lib/testing'

import type { SlotIssueView } from '@/lib/runner'

import { HostCommands, NibfinHostState, SlotJob, WorkerSections, type Opener } from './worker-sections'

const nh: NibfinHostReport = {
  installed: true,
  service: 'active',
  image: 'ghcr.io/taco3064/nibfin@sha256:aaaa',
  name: 'box',
  link: { state: 'connected', since: '2026-12-01T10:00:00Z' },
  shared: { total: 2, busy: 1 },
  jobsAuto: true,
  slots: [{ provider: 'claude', total: 2, busy: 1 }],
  jobs: [{ id: '0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11', repo: 'acme/web', issue: 42, stage: 'deliver', provider: 'claude', state: 'running', startedAt: '2026-12-01T10:05:00Z' }],
}

const hostWorker: NibfinReport = {
  path: 'worker',
  source: 'host',
  host: 'present',
  workers: [
    {
      url: 'https://nibfin-42.octo.workers.dev',
      owner: 'octo',
      queue: { queued: 3, running: 1, hostsOnline: 1, hostsTotal: 2 },
      records: [{ repo: 'acme/web', issue: 41, stage: 'shape', host: 'box', startedAt: new Date(Date.now() - 3600_000).toISOString(), endedAt: new Date(Date.now() - 1800_000).toISOString(), result: 'success' }],
      repos: [{ repo: 'acme/web', worker: 'https://nibfin-42.octo.workers.dev' }],
    },
  ],
}

function view(n: NibfinReport, host?: NibfinHostReport): PersonView {
  return {
    nibfin: n,
    host: {
      host: { describe: 'podman machine m', running: true },
      memory: { totalKB: 16 << 20, availableKB: 9 << 20 },
      providers: [{ provider: 'claude', loggedIn: true }],
      ...(host ? { nibfinHost: host } : {}),
    },
    latestImage: {},
    githubHost: 'github.com',
    repos: [],
    truncated: false,
    nibfinRepos: [],
  }
}

const render = (v: PersonView) => renderToStaticMarkup(<WorkerSections data={v} has={() => true} open={() => {}} />)

describe('WorkerSections', () => {
  it('shows the concurrent jobs, the running job with its log, the Worker and the last 24 hours', () => {
    const html = render(view(hostWorker, nh))
    expect(html).toContain('1 busy of 2')
    expect(html).toContain('Automatic')
    expect(html.match(/data-running-job=/g)).toHaveLength(1)
    expect(html).toContain('href="https://github.com/acme/web/issues/42"')
    expect(html).toContain('data-action="open-log"')
    expect(html).toContain('Connected to the Worker')
    expect(html).toContain('data-slot="queue"')
    expect(html).toContain('data-slot="concurrency"')
    expect(html).toContain('data-slot="current-count"')
    expect(html).toContain(' at once, first at ')
    expect(html).toContain('data-open="upgrade"')
    expect(html).not.toContain('data-note="records-error"')
  })

  it('counts the jobs two providers share once', () => {
    const slots = [
      { provider: 'claude', total: 5, busy: 1 },
      { provider: 'codex', total: 5, busy: 1 },
    ]
    const jobs = [nh.jobs![0]!, { ...nh.jobs![0]!, id: '1c9f7d2f-5d2b-4a7f-8b4a-3a2c7a1dae22', provider: 'codex' }]
    const html = render(view(hostWorker, { ...nh, shared: { total: 5, busy: 2 }, jobsAuto: false, slots, jobs }))
    expect(html).toContain('2 busy of 5')
    expect(html).toContain('Fixed')
    expect(html.match(/data-ring="busy"/g)).toHaveLength(2)
    expect(html.match(/data-ring="idle"/g)).toHaveLength(3)
    expect(html.match(/data-running-job=/g)).toHaveLength(2)
    expect(html.match(/1 busy on this station/g)).toHaveLength(2)
    expect(html).not.toContain('of 10')
  })

  it('lists the Worker jobs in order with their waiting reason, and each diagnostic', () => {
    const w = hostWorker.workers![0]
    const sha = '0123456789abcdef0123456789abcdef01234567'
    const html = render(
      view(
        {
          ...hostWorker,
          workers: [
            {
              ...w,
              jobs: [
                { repo: 'acme/web', issue: 43, stage: 'deliver', state: 'running', host: 'laptop', online: false, waiting: 'HOST_OFFLINE' },
                { repo: 'acme/web', issue: 44, stage: 'shape', state: 'running', host: 'desktop', online: true },
                { repo: 'acme/web', sha, stage: 'route', state: 'queued', waiting: 'NO_HOST' },
                { repo: 'acme/web', issue: 45, stage: 'scope', state: 'queued', waiting: 'LATER_CODE' },
              ],
              diagnostics: [{ repo: 'acme/web', code: 'OFFLINE_REQUEUE_INVALID', message: 'The default of 60 minutes applies.' }],
              jobsError: { code: 'worker_error', message: 'listed 1 job(s) or diagnostic(s)' },
            },
          ],
        },
        nh,
      ),
    )
    expect(html.match(/data-queue-job/g)).toHaveLength(4)
    expect(html).toContain('href="https://github.com/acme/web/issues/43"')
    expect(html).toContain('laptop · offline')
    expect(html).toContain('desktop · online')
    expect(html).toContain('Waits for this station to come back, or to be taken back after the offline limit')
    expect(html).toContain('acme/web@0123456789ab<')
    expect(html).toContain('Waits for a station that may run it to connect')
    expect(html).toContain('>LATER_CODE<')
    expect(html.indexOf('issues/43')).toBeLessThan(html.indexOf('issues/44'))
    expect(html).toContain('data-note="worker-diagnostic"')
    expect(html).toContain('The default of 60 minutes applies.')
    expect(html).toContain('OFFLINE_REQUEUE_INVALID')
    expect(html).toContain('listed 1 job(s) or diagnostic(s)')
  })

  it('names a verify job by its repository alone', () => {
    const w = hostWorker.workers![0]
    const html = render(view({ ...hostWorker, workers: [{ ...w, jobs: [{ repo: 'acme/web', stage: 'verify', state: 'queued', waiting: 'EARLIER_JOB' }] }] }, nh))
    expect(html).toContain('>acme/web</span>')
    expect(html).not.toContain('acme/web@')
    expect(html).toContain('Waits for an earlier job of the same Issue, commit or verification line')
  })

  it('shows only the counts for an earlier Worker or an empty queue, and a diagnostic without jobs', () => {
    for (const jobs of [undefined, []]) {
      const html = render(view({ ...hostWorker, workers: [{ ...hostWorker.workers![0], jobs }] }, nh))
      expect(html).toContain('data-slot="queue"')
      expect(html).not.toContain('data-slot="queue-jobs"')
      expect(html).not.toContain('data-note="worker-diagnostic"')
    }
    const html = render(view({ ...hostWorker, workers: [{ ...hostWorker.workers![0], jobs: [], diagnostics: [{ repo: 'acme/web', code: 'LATER', message: 'Something is wrong.' }] }] }, nh))
    expect(html).toContain('Something is wrong.')
  })

  it("lists each installation's report under its account, the build and note once", () => {
    const w = hostWorker.workers![0]
    const html = render(view({ ...hostWorker, build: 'abcdef0123456789', workers: [{ ...w, installation: 10 }, { ...w, installation: 20, owner: undefined, queue: undefined, queueError: { code: 'worker_quota_exceeded', message: 'it recovers at 00:00 UTC' } }] }, nh))
    expect(html.match(/data-card="worker"/g)).toHaveLength(2)
    expect(html).toContain('of octo<')
    expect(html).toContain('of installation 20<')
    expect(html.match(/build abcdef012345/g)).toHaveLength(1)
    expect(html).toContain('worker_quota_exceeded')
    expect(html).toContain('it recovers at 00:00 UTC')
    const without = render(view({ path: 'worker', source: 'gist', host: 'absent', note: 'no station', buildError: { code: 'worker_error', message: 'down' }, workers: [{ url: 'u', installation: 10, owner: 'octo', repos: [{ repo: 'acme/web', worker: 'u' }], queueError: { code: 'host_missing', message: 'queue-less' } }, { url: 'u', installation: 20, repos: [] }] }))
    expect(without.match(/data-note="gist-source"/g)).toHaveLength(1)
    expect(without.match(/data-slot="registrations"/g)).toHaveLength(2)
    // A failed queue read shows on the stationless card.
    expect(without.slice(without.indexOf('data-card="worker"'), without.indexOf('data-card="timeline"'))).toContain('queue-less')
  })

  it('shows an unreadable host as unknown, with no card', () => {
    const n: NibfinReport = { path: 'worker', source: 'gist', host: 'unknown', hostError: { code: 'machine_stopped', message: 'm is stopped' }, note: 'could not be read', workers: [{ url: 'u', repos: [], queueError: { code: 'host_missing', message: 'could not be read' } }] }
    const html = render(view(n, { installed: null, slots: [], jobs: [], error: { code: 'machine_stopped', message: 'm is stopped' } }))
    expect(html).toContain('data-note="host-unknown"')
    expect(html).toContain('machine_stopped')
    expect(html).not.toContain('data-card="station"')
    expect(html).not.toContain('data-provider="claude"')
    expect(html).toContain('data-note="records-error"')
    expect(html).toContain('host_missing')
  })

  it('shows an absent station without jobs and says why the records are missing', () => {
    const n: NibfinReport = { path: 'worker', source: 'gist', host: 'absent', note: 'this machine has no nibfin-host yet; run gh nibfin station add to see the job records, the queued and running jobs and the Worker\'s diagnostics', workers: [] }
    const html = render(view(n, { installed: false, slots: [], jobs: [] }))
    expect(html).toContain('Not on this host')
    expect(html).toContain('Not on this machine.')
    expect(html).toContain('station add')
  })

  it('shows a stopped service and a refused key', () => {
    const html = render(view(hostWorker, { ...nh, service: 'inactive', link: undefined }))
    expect(html).toContain('Service inactive')
    expect(html).toContain('data-ring="offline"')
    expect(render(view(hostWorker, { ...nh, link: { state: 'key-refused' } }))).toContain('Host key refused')
    expect(render(view(hostWorker, { ...nh, link: { state: 'connecting' } }))).toContain('Connecting to the Worker')
  })
})

describe('the record list of a source without local data', () => {
  it('shows a job stopped by its closed Issue in the neutral tone and other codes as failures', () => {
    const record = (result: string) => ({ ...hostWorker.workers![0]!.records![0]!, result })
    const n: NibfinReport = { ...hostWorker, workers: [{ ...hostWorker.workers![0]!, records: [record('ISSUE_CLOSED'), record('JOB_FAILED')] }] }
    const html = renderToStaticMarkup(
      <DataSourceContext value={fakeSource({ localData: false })}>
        <WorkerSections data={view(n)} has={() => true} open={() => {}} />
      </DataSourceContext>,
    )
    const badges = [...html.matchAll(/<span[^>]*data-badge="record-result"[^>]*>.*?<\/span>/g)].map((m) => m[0])
    expect(badges).toHaveLength(2)
    expect(badges[0]).toContain('Stopped: Issue closed')
    expect(badges[0]).toContain(tones.neutral.split(' ')[1])
    expect(badges[0]).not.toContain('text-danger')
    expect(badges[1]).toContain('JOB_FAILED')
    expect(badges[1]).toContain('text-danger')
  })
})

describe('SlotJob', () => {
  const job = { id: '0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11', repo: 'acme/web', issue: 42, stage: 'shape', state: 'running', startedAt: new Date(Date.now() - 120_000).toISOString() }
  const issue = { number: 42, title: 'Make the thing work', url: 'https://github.com/acme/web/issues/42', labels: ['scope'], pause: false, pending: false, createdAt: '2026-12-01T00:00:00Z' }
  const draw = (j: typeof job | Omit<typeof job, 'issue'>, view: SlotIssueView) =>
    renderToStaticMarkup(<SlotJob job={j as typeof job} now={Date.now()} view={view} loading={new Set()} onChanged={() => {}} />)

  it('draws a read Issue with the shared Issue element, the stage, time and log', () => {
    const html = draw(job, { kind: 'found', issue, repo: 'acme/web', access: { permission: 'WRITE' } })
    expect(html).toContain('data-issue="https://github.com/acme/web/issues/42"')
    expect(html).toContain('Make the thing work')
    expect(html).toContain('acme/web')
    expect(html).not.toContain('github.com/acme/web#')
    expect(html).toContain('shape')
    expect(html).toContain('2m')
    expect(html).toContain('data-action="open-log"')
  })

  it('shows the link, the stage and why when the Issue could not be read', () => {
    const html = draw(job, { kind: 'failed', error: { code: 'gh_failed', message: 'HTTP 502' } })
    expect(html).not.toContain('data-issue=')
    expect(html).toContain('href="https://github.com/acme/web/issues/42"')
    expect(html).toContain('shape')
    expect(html).toContain('Issue could not be read: gh_failed: HTTP 502')
    expect(html).toContain('data-action="open-log"')
  })

  it('shows the link and a reading note while reading, and a note for a missing Issue', () => {
    const reading = draw(job, { kind: 'reading' })
    expect(reading).toContain('Reading the Issue…')
    expect(reading).toContain('issues/42')
    const missing = draw(job, { kind: 'missing' })
    expect(missing).toContain('#42 is not among the open Issues of acme/web.')
    expect(missing).not.toContain('data-issue=')
  })

  it('shows the repository for a job without an Issue', () => {
    const { issue: _drop, ...bare } = job
    const html = draw(bare, { kind: 'none' })
    expect(html).toContain('acme/web')
    expect(html).not.toContain('data-issue=')
    expect(html).not.toContain('issues/')
    expect(html).toContain('shape')
  })
})

describe('verification slots', () => {
  const queue = hostWorker.workers![0].queue!
  const reported: NibfinReport = { ...hostWorker, workers: [{ ...hostWorker.workers![0], queue: { ...queue, verification: { total: 5, busy: 3 } } }] }

  it('shows them apart from the providers jobs, with busy of total', () => {
    const html = render(view(reported, { ...nh, verification: { total: 2, busy: 1 } }))
    expect(html).toContain('data-card="verification"')
    expect(html).toContain('1 busy of 2')
    expect(html).toContain('Verification jobs busy')
    expect(html).toContain('3 of 5')
    // The concurrent jobs stay apart from them.
    expect(html).toContain('1 busy of 2')
    expect(html.match(/data-ring=/g)).toHaveLength(4)
    const card = html.slice(html.indexOf('data-card="verification"'), html.indexOf('data-card="worker"'))
    expect(card).not.toContain('Runner')
    expect(card).not.toContain('Offline')
  })

  it('marks them offline when the host is not connected, and says when there are none', () => {
    expect(render(view(hostWorker, { ...nh, link: { state: 'connecting' }, verification: { total: 1, busy: 0 } }))).toContain('data-ring="offline"')
    expect(render(view(hostWorker, { ...nh, verification: { total: 0, busy: 0 } }))).toContain('None on this host')
  })

  it('shows nothing when neither reports them', () => {
    const html = render(view(hostWorker, nh))
    expect(html).not.toContain('data-card="verification"')
    expect(html).not.toContain('Verification')
  })
})

// press clicks every button of an element tree built by a component without
// hooks and returns what each one asked the view to open.
function press(build: (open: Opener) => ReactNode): unknown[] {
  const asked: unknown[] = []
  const walk = (node: ReactNode) => {
    if (Array.isArray(node)) node.forEach(walk)
    else if (isValidElement<{ onClick?: () => void; children?: ReactNode }>(node)) {
      node.props.onClick?.()
      walk(node.props.children)
    }
  }
  walk(build((api, preset) => asked.push([api, preset])))
  return asked
}

describe('WorkerSections host commands', () => {
  const worker = hostWorker.workers![0]!
  const apis = ['station-code', 'station-list', 'station-revoke']
  const html = (v: PersonView, listed: string[]) => renderToStaticMarkup(<WorkerSections data={v} has={(a) => listed.includes(a)} open={() => {}} />)

  it('offers the three commands on a Worker card only when the schema lists them', () => {
    const all = html(view(hostWorker, nh), apis)
    for (const api of apis) expect(all).toContain(`data-open="${api}"`)
    const none = html(view(hostWorker, nh), ['station-add'])
    expect(none).not.toContain('data-slot="host-commands"')
    for (const api of apis) expect(none).not.toContain(`data-open="${api}"`)
  })

  it("presets an organization Worker's org", () => {
    const org = { ...worker, owner: 'acme', ownerType: 'Organization' }
    expect(press((open) => HostCommands({ worker: org, open, has: () => true }))).toEqual(apis.map((a) => [a, { org: 'acme' }]))
    expect(press((open) => HostCommands({ worker, open, has: () => true }))).toEqual(apis.map((a) => [a, {}]))
  })

  it('offers to host an installation, without a provider, only with an installed nibfin-host', () => {
    expect(html(view(hostWorker, nh), ['station-add'])).toContain('data-slot="host-installation"')
    expect(html(view(hostWorker), ['station-add'])).not.toContain('data-slot="host-installation"')
    expect(html(view(hostWorker, nh), apis)).not.toContain('data-slot="host-installation"')
    expect(press((open) => NibfinHostState({ nh, open }))).toEqual([['station-add', {}]])
  })
})
