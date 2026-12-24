import { describe, expect, it } from 'vitest'

import { runCounts } from '@/lib/person'
import { runBucket, runsView } from '@/lib/issue'
import {
  concurrency,
  hostWorker,
  imageLight,
  jobRun,
  jobStates,
  localStation,
  noLocalStation,
  recordsNote,
  runsLight,
  stationJobs,
  verificationSlots,
  waitingWords,
  withNibfinHost,
  workerLight,
} from '@/lib/nibfin'
import { landingView, noStation } from '@/lib/shell'
import type { HostJob, HostReport, NibfinHostReport, NibfinReport, PersonView, WorkerRecord } from '@/lib/status'

const job = (over: Partial<HostJob> = {}): HostJob => ({
  id: '0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11',
  repo: 'o/r',
  issue: 7,
  stage: 'deliver',
  provider: 'claude',
  state: 'running',
  startedAt: '2026-12-01T10:05:00Z',
  ...over,
})

const nibfinHost = (over: Partial<NibfinHostReport> = {}): NibfinHostReport => ({
  installed: true,
  service: 'active',
  image: 'img@sha256:a',
  name: 'box',
  link: { state: 'connected', since: '2026-12-01T10:00:00Z' },
  shared: { total: 2, busy: 1 },
  jobsAuto: true,
  slots: [{ provider: 'claude', total: 2, busy: 1 }],
  jobs: [job()],
  ...over,
})

const host = (nh?: NibfinHostReport): HostReport => ({
  host: { describe: 'fake', running: true },
  memory: { totalKB: 0, availableKB: 0 },
  providers: [],
  ...(nh ? { nibfinHost: nh } : {}),
})

const worker = (over: Partial<NibfinReport> = {}): NibfinReport => ({ path: 'worker', source: 'host', host: 'present', workers: [], ...over })

const record = (over: Partial<WorkerRecord> = {}): WorkerRecord => ({
  repo: 'o/r',
  issue: 7,
  stage: 'shape',
  host: 'box',
  startedAt: '2026-12-01T01:00:00Z',
  endedAt: '2026-12-01T02:00:00Z',
  result: 'success',
  ...over,
})

describe('waitingWords', () => {
  it('says each reason in words', () => {
    expect(waitingWords('EARLIER_JOB')).toBe('waits for an earlier job of the same Issue, commit or verification line')
    expect(waitingWords('NO_HOST')).toBe('waits for a station that may run it to connect')
    expect(waitingWords('NO_FREE_SLOT')).toBe('waits for a free job on a connected station')
    expect(waitingWords('HOST_OFFLINE')).toBe('waits for this station to come back, or to be taken back after the offline limit')
    expect(waitingWords('NEXT_EVENT')).toBe('starts with the next event the Worker handles')
  })

  it('shows an unknown code as it is, also one named like an object member', () => {
    expect(waitingWords('LATER_CODE')).toBe('LATER_CODE')
    expect(waitingWords('constructor')).toBe('constructor')
  })
})

describe('stationJobs', () => {
  it('counts the shared jobs once, however many providers share them', () => {
    const slots = [
      { provider: 'claude', total: 5, busy: 1 },
      { provider: 'other', total: 5, busy: 1 },
    ]
    expect(stationJobs(nibfinHost({ shared: { total: 5, busy: 2 }, slots }))).toMatchObject({ total: 5, busy: 2, auto: true, online: true })
    expect(stationJobs(nibfinHost({ jobsAuto: undefined })).auto).toBe(false)
  })

  it('lists every running agent job in start order, also above the total', () => {
    const jobs = [
      job({ id: 'late', startedAt: '2026-12-01T11:00:00Z' }),
      job({ id: 'early' }),
      job({ id: 'route', stage: 'route' }),
      job({ id: 'finish', stage: 'finish' }),
      job({ id: 'verify', stage: 'verify' }),
      job({ id: 'held', state: 'held' }),
    ]
    const station = stationJobs(nibfinHost({ shared: { total: 1, busy: 2 }, jobs }))
    expect(station.jobs.map((j) => j.id)).toEqual(['early', 'late'])
    expect(station).toMatchObject({ total: 1, busy: 2 })
  })

  it('has nothing without a provider', () => {
    expect(stationJobs(nibfinHost({ shared: undefined, jobs: null }))).toMatchObject({ total: 0, busy: 0, jobs: [] })
  })

  it('gives one state per job, offline without a connected, active service', () => {
    expect(jobStates(3, 1, true)).toEqual(['busy', 'idle', 'idle'])
    expect(jobStates(1, 2, true)).toEqual(['busy'])
    expect(jobStates(2, 1, false)).toEqual(['offline', 'offline'])
    expect(stationJobs(nibfinHost({ link: { state: 'connecting' } })).online).toBe(false)
    expect(stationJobs(nibfinHost({ service: 'inactive', link: undefined })).online).toBe(false)
  })
})

describe('localStation and the onboarding choice', () => {
  const view = (n: NibfinReport, nh?: NibfinHostReport): PersonView => ({
    nibfin: n,
    host: host(nh),
    latestImage: {},
    githubHost: 'github.com',
    repos: [],
    truncated: false,
    nibfinRepos: [],
  })

  it('counts a present host', () => {
    expect(localStation(view(worker(), nibfinHost()))).toEqual({ kind: 'station', total: 2, busy: 1, online: true })
    expect(noStation(view(worker(), nibfinHost()))).toBe(false)
    expect(landingView(view(worker(), nibfinHost()))).toBe('person')
  })

  it('onboards an absent host or a station without a provider', () => {
    const absent = view(worker({ source: 'gist', host: 'absent' }))
    expect(localStation(absent)).toEqual({ kind: 'absent' })
    expect(noLocalStation(absent)).toBe(true)
    expect(landingView(absent)).toBe('station')
    const empty = view(worker(), nibfinHost({ slots: [], shared: undefined }))
    expect(noStation(empty)).toBe(true)
    expect(noStation(view(worker(), nibfinHost({ installed: false })))).toBe(true)
  })

  it('never onboards an unknown host', () => {
    const stopped = view(worker({ source: 'gist', host: 'unknown', hostError: { code: 'machine_stopped', message: 'stopped' } }))
    expect(localStation(stopped)).toEqual({ kind: 'unknown', error: { code: 'machine_stopped', message: 'stopped' } })
    expect(noStation(stopped)).toBe(false)
    expect(landingView(stopped)).toBe('person')
    expect(localStation(view(worker(), nibfinHost({ installed: null, error: { code: 'podman_failed', message: 'x' } })))).toMatchObject({ kind: 'unknown' })
  })

  it('takes a pushed nibfin-host report', () => {
    const v = withNibfinHost(view(worker(), nibfinHost()), nibfinHost({ jobs: [] }))
    expect(v.host.nibfinHost?.jobs).toEqual([])
    expect(v.host.host.describe).toBe('fake')
  })
})

describe('concurrency', () => {
  const from = '2026-12-01T00:00:00Z'
  const to = '2026-12-02T00:00:00Z'
  const at = (iso: string) => Date.parse(iso)
  const counts = (c: ReturnType<typeof concurrency>) => c.steps.map((x) => [(x.from - at(from)) / 3600_000, (x.to - at(from)) / 3600_000, x.count])

  it('counts overlapping records, not ones that only follow each other', () => {
    const c = concurrency(
      [
        record(),
        record({ startedAt: '2026-12-01T01:30:00Z', endedAt: '2026-12-01T03:00:00Z', result: 'JOB_FAILED' }),
        record({ startedAt: '2026-12-01T03:00:00Z', endedAt: '2026-12-01T04:00:00Z' }),
      ],
      [],
      'box',
      from,
      to,
    )
    expect(counts(c)).toEqual([
      [0, 1, 0],
      [1, 1.5, 1],
      [1.5, 2, 2],
      [2, 4, 1],
      [4, 24, 0],
    ])
    expect(c.peak).toBe(2)
    expect(c.peakAt).toBe(at('2026-12-01T01:30:00Z'))
  })

  it('leaves out other hosts, light stages, verification and records outside the window', () => {
    const c = concurrency(
      [
        record({ host: 'other' }),
        record({ stage: 'route' }),
        record({ stage: 'finish' }),
        record({ stage: 'verify', issue: undefined }),
        record({ startedAt: '2026-11-29T00:00:00Z', endedAt: '2026-11-29T01:00:00Z' }),
        record({ endedAt: 'bad' }),
      ],
      [job({ stage: 'verify' })],
      'box',
      from,
      to,
    )
    expect(counts(c)).toEqual([[0, 24, 0]])
    expect(c).toMatchObject({ peak: 0 })
    expect(c.peakAt).toBeUndefined()
    expect(concurrency([record()], [], 'box', to, from).steps).toEqual([])
  })

  it('counts running jobs until now and clips to the window', () => {
    const c = concurrency(
      [record({ startedAt: '2026-11-30T23:00:00Z', endedAt: '2026-12-01T01:00:00Z' })],
      [job({ startedAt: '2026-12-01T23:00:00Z' }), job({ startedAt: '2026-11-30T00:00:00Z' })],
      'box',
      from,
      to,
    )
    expect(counts(c)).toEqual([
      [0, 1, 2],
      [1, 23, 1],
      [23, 24, 2],
    ])
  })
})

describe('the Worker reports', () => {
  it('finds the host Worker and why records are missing', () => {
    const w = { url: 'u', repos: [] }
    expect(hostWorker(worker({ workers: [w] }))).toBe(w)
    expect(hostWorker(worker({ source: 'gist', workers: [w] }))).toBeUndefined()
    expect(recordsNote(worker({ workers: [w] }))).toBeUndefined()
    expect(recordsNote(worker({ workers: [{ ...w, statusError: { code: 'worker_error', message: 'refused' } }] }))?.code).toBe('worker_error')
    expect(recordsNote(worker({ source: 'gist', note: 'no host', workers: [] }))).toEqual({ code: 'host_missing', message: 'no host' })
    expect(recordsNote(undefined)?.code).toBe('host_missing')
  })
})

describe('the health lights', () => {
  it('reads the last job', () => {
    expect(runsLight({ lastJob: record() })).toMatchObject({ tone: 'success', detail: 'shape of #7' })
    expect(runsLight({ lastJob: record({ issue: undefined, sha: 'x', result: 'JOB_FAILED' }) })).toMatchObject({ tone: 'danger', detail: 'shape of a commit: JOB_FAILED' })
    expect(runsLight({ lastJob: record({ repo: 'acme/web', issue: undefined, stage: 'verify' }) })).toMatchObject({ tone: 'success', detail: 'verify of acme/web' })
    expect(runsLight({ lastJobError: { code: 'host_missing', message: 'm' } })).toMatchObject({ tone: 'warning', label: 'Unknown' })
    expect(runsLight({})).toMatchObject({ tone: 'neutral' })
  })

  it('shows a job stopped by its closed Issue as neutral, not failed', () => {
    expect(runsLight({ lastJob: record({ result: 'ISSUE_CLOSED' }) })).toEqual({ tone: 'neutral', label: 'Stopped: Issue closed', detail: 'shape of #7' })
    expect(runsLight({ lastJob: record({ result: 'STAGE_BLOCKED' }) })).toMatchObject({ tone: 'danger', detail: 'shape of #7: STAGE_BLOCKED' })
  })

  it('compares the nibfin-host image', () => {
    const v = { nibfin: worker(), host: host(nibfinHost()) }
    expect(imageLight(v, { ref: 'img@sha256:a' }).tone).toBe('success')
    expect(imageLight(v, { ref: 'img@sha256:b' }).tone).toBe('warning')
    expect(imageLight(v, {}).label).toBe('Latest not read')
    expect(imageLight({ nibfin: worker(), host: host(nibfinHost({ image: undefined })) }, { ref: 'x' }).label).toBe('Unknown')
    expect(imageLight({ nibfin: worker({ host: 'absent' }), host: host() }, { ref: 'x' }).label).toBe('No local station')
    const unknown = imageLight({ nibfin: worker({ host: 'unknown', hostError: { code: 'machine_stopped', message: 'm' } }), host: host() }, { ref: 'x' })
    expect(unknown).toMatchObject({ tone: 'warning', detail: 'machine_stopped: m' })
    expect(imageLight({ nibfin: worker({ host: 'unknown' }), host: host() }, {}).detail).toBeUndefined()
  })

  it('reads the Worker connection', () => {
    const v = (nh: NibfinHostReport) => ({ nibfin: worker(), host: host(nh) })
    expect(workerLight(v(nibfinHost())).tone).toBe('success')
    expect(workerLight(v(nibfinHost({ link: { state: 'key-refused' } }))).tone).toBe('danger')
    expect(workerLight(v(nibfinHost({ link: { state: 'connecting' } }))).label).toBe('Connecting')
    expect(workerLight(v(nibfinHost({ link: undefined, service: 'failed' }))).detail).toBe('nibfin-host is failed')
    expect(workerLight(v(nibfinHost({ link: { state: 'connected' } }))).detail).toBeUndefined()
    const gist = (workers: NibfinReport['workers'], error?: NibfinReport['error']) => ({ nibfin: worker({ source: 'gist', host: 'absent', workers, error }), host: host() })
    expect(workerLight(gist([{ url: 'u', repos: [], queue: { queued: 0, running: 0, hostsOnline: 0, hostsTotal: 0 } }])).tone).toBe('success')
    // Without a station the build says whether the Worker answered, whatever the queue read says.
    const stationless = gist([{ url: 'u', repos: [], queueError: { code: 'host_missing', message: 'no station' } }])
    expect(workerLight(stationless)).toEqual({ tone: 'success', label: 'The Worker answered' })
    expect(workerLight({ ...stationless, nibfin: { ...stationless.nibfin, build: 'abcdef0123456789' } }).detail).toBe('build abcdef012345')
    expect(workerLight({ ...stationless, nibfin: { ...stationless.nibfin, buildError: { code: 'worker_error', message: 'down' } } })).toMatchObject({ tone: 'danger', detail: 'worker_error: down' })
    expect(workerLight(gist([], { code: 'worker_missing', message: 'none' }))).toMatchObject({ label: 'No Worker found', detail: 'worker_missing: none' })
    expect(workerLight(gist(undefined)).detail).toBeUndefined()
  })
})

describe('jobs as runs', () => {
  it('keeps a held job reason apart from the run name', () => {
    const held = jobRun({ stage: 'route', state: 'held', code: 'C', reason: 'cause; next step', startedAt: 't' }, 'o/r')
    expect(held).toMatchObject({ name: 'route · held C · on this host', reason: 'cause; next step' })
    expect(jobRun({ stage: 'route', state: 'held', code: 'C', startedAt: 't' }, 'o/r')).not.toHaveProperty('reason')
    expect(jobRun({ stage: 'route', state: 'running', reason: 'stale', startedAt: 't' }, 'o/r')).not.toHaveProperty('reason')
  })

  it('maps each job state', () => {
    expect(jobRun({ stage: 'shape', state: 'done', result: 'success', host: 'box', startedAt: 't' }, 'o/r')).toMatchObject({
      name: 'shape · success · on box',
      status: 'completed',
      conclusion: 'success',
      url: '',
    })
    expect(jobRun({ stage: 'shape', state: 'done', result: 'JOB_FAILED', startedAt: 't' }, 'o/r')).toMatchObject({ name: 'shape · JOB_FAILED', conclusion: 'failure' })
    expect(jobRun({ stage: 'deliver', state: 'held', code: 'HOST_GIT_FAILED', startedAt: 't', id: 'j' }, 'o/r')).toMatchObject({
      name: 'deliver · held HOST_GIT_FAILED · on this host',
      conclusion: 'failure',
      jobId: 'j',
    })
    expect(jobRun({ stage: 'deliver', state: 'held', startedAt: 't' }, 'o/r').name).toBe('deliver · held · on this host')
    expect(jobRun({ stage: 'deliver', state: 'running', startedAt: 't', id: 'j' }, 'o/r')).toMatchObject({ conclusion: null, status: 'running', jobId: 'j' })
  })

  it('concludes a job stopped by its closed Issue as stopped, in the neutral bucket', () => {
    const run = jobRun({ stage: 'deliver', state: 'done', result: 'ISSUE_CLOSED', host: 'box', startedAt: 't', id: 'j' }, 'o/r')
    expect(run).toMatchObject({ name: 'deliver · Stopped: Issue closed · on box', status: 'completed', conclusion: 'stopped', jobId: 'j' })
    expect(runBucket(run)).toBe('skipped')
    expect(runBucket(jobRun({ stage: 'deliver', state: 'done', result: 'STAGE_BLOCKED' }, 'o/r'))).toBe('failed')
  })

  it('makes the Issue runs of its jobs', () => {
    const issue = {
      number: 7,
      title: 't',
      url: 'u',
      labels: [],
      pause: false,
      pending: false,
      createdAt: 'c',
      runs: [],
      jobs: [
        { stage: 'shape', state: 'done' as const, result: 'success', startedAt: '2026-12-01T01:00:00Z' },
        { stage: 'deliver', state: 'running' as const, startedAt: '2026-12-01T02:00:00Z', id: 'j' },
      ],
    }
    const v = runsView(issue, 'o/r')
    expect(v.runs.map((r) => r.name)).toEqual(['deliver · on this host', 'shape · success'])
    expect(v.runs[0].repo).toBe('o/r')
    expect(runsView({ ...issue, jobs: undefined, jobsError: { code: 'host_missing', message: 'm' } }).notes).toEqual([
      { kind: 'failed', error: { code: 'host_missing', message: 'm' } },
    ])
    expect(runsView({ ...issue, jobs: null }).notes).toEqual([{ kind: 'notRead' }])
    const counts = runCounts({ host: host(), latestImage: {}, githubHost: 'g', repos: [{ repo: 'o/r', issues: [issue], permission: null }], truncated: false, nibfinRepos: [] })
    expect(counts).toMatchObject({ total: 2, succeeded: 1, running: 1, incomplete: false })
  })
})

describe('verification slots are not concurrent jobs', () => {
  const nh = { installed: true, service: 'active', link: { state: 'connected' }, slots: [], jobs: [], verification: { total: 2, busy: 1 } }

  it('gives one state per slot', () => {
    expect(verificationSlots(nh)?.states).toEqual(['busy', 'idle'])
    expect(verificationSlots({ ...nh, service: 'inactive' })?.states).toEqual(['offline', 'offline'])
    expect(verificationSlots({ ...nh, verification: undefined })).toBeUndefined()
  })

  it('never counts them as concurrent jobs', () => {
    const view = { host: { host: { describe: 'box', running: true }, memory: { totalKB: 1, availableKB: 1 }, providers: [], nibfinHost: nh } }
    expect(localStation(view)).toMatchObject({ kind: 'station', total: 0 })
    expect(noLocalStation(view)).toBe(true)
  })
})

describe('jobRun of a Worker queue job', () => {
  it('names its station or no place, and gives no time', () => {
    expect(jobRun({ stage: 'deliver', state: 'running', host: 'h1' }, 'o/r')).toMatchObject({ name: 'deliver · on h1', createdAt: '' })
    expect(jobRun({ stage: 'shape', state: 'held', code: 'NO_HOST' }, 'o/r').name).toBe('shape · held NO_HOST')
    expect(jobRun({ stage: 'shape', state: 'running', startedAt: '2026-01-01T00:00:00Z' }, 'o/r').name).toBe('shape · on this host')
  })
})
