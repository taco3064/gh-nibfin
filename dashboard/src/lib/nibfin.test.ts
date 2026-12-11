import { describe, expect, it } from 'vitest'

import { runCounts } from '@/lib/person'
import { runsView } from '@/lib/issue'
import {
  busyLanes,
  hostWorker,
  imageLight,
  jobRun,
  localRunners,
  noLocalRunner,
  recordsNote,
  runnerCards,
  runsLight,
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
    expect(waitingWords('EARLIER_JOB')).toBe('waits for an earlier job of the same Issue or commit')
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

describe('runnerCards', () => {
  it('gives one card per slot, busy first with its job', () => {
    const cards = runnerCards(nibfinHost())
    expect(cards.map((c) => c.state)).toEqual(['busy', 'idle'])
    expect(cards[0].job?.issue).toBe(7)
    expect(cards[1].job).toBeUndefined()
  })

  it('leaves the light stages and held jobs out of the slots', () => {
    const cards = runnerCards(nibfinHost({ slots: [{ provider: 'claude', total: 1, busy: 0 }], jobs: [job({ stage: 'finish' }), job({ state: 'held' })] }))
    expect(cards.map((c) => c.state)).toEqual(['idle'])
  })

  it('makes every slot offline without a connected, active service', () => {
    expect(runnerCards(nibfinHost({ link: { state: 'connecting' } })).map((c) => c.state)).toEqual(['offline', 'offline'])
    expect(runnerCards(nibfinHost({ service: 'inactive', link: undefined })).every((c) => c.state === 'offline' && !c.job)).toBe(true)
    expect(runnerCards(nibfinHost({ slots: null }))).toEqual([])
  })
})

describe('localRunners and the onboarding choice', () => {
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
    expect(localRunners(view(worker(), nibfinHost()))).toEqual({ kind: 'slots', total: 2, online: 2, busy: 1 })
    expect(noStation(view(worker(), nibfinHost()))).toBe(false)
    expect(landingView(view(worker(), nibfinHost()))).toBe('person')
  })

  it('onboards an absent host or one without slots', () => {
    const absent = view(worker({ source: 'gist', host: 'absent' }))
    expect(localRunners(absent)).toEqual({ kind: 'absent' })
    expect(noLocalRunner(absent)).toBe(true)
    expect(landingView(absent)).toBe('station')
    const empty = view(worker(), nibfinHost({ slots: [] }))
    expect(noStation(empty)).toBe(true)
    expect(noStation(view(worker(), nibfinHost({ installed: false })))).toBe(true)
  })

  it('never onboards an unknown host', () => {
    const stopped = view(worker({ source: 'gist', host: 'unknown', hostError: { code: 'machine_stopped', message: 'stopped' } }))
    expect(localRunners(stopped)).toEqual({ kind: 'unknown', error: { code: 'machine_stopped', message: 'stopped' } })
    expect(noStation(stopped)).toBe(false)
    expect(landingView(stopped)).toBe('person')
    expect(localRunners(view(worker(), nibfinHost({ installed: null, error: { code: 'podman_failed', message: 'x' } })))).toMatchObject({ kind: 'unknown' })
  })

  it('takes a pushed nibfin-host report', () => {
    const v = withNibfinHost(view(worker(), nibfinHost()), nibfinHost({ jobs: [] }))
    expect(v.host.nibfinHost?.jobs).toEqual([])
    expect(v.host.host.describe).toBe('fake')
  })
})

describe('busyLanes', () => {
  const from = '2026-12-01T00:00:00Z'
  const to = '2026-12-02T00:00:00Z'

  it('packs overlapping jobs into lanes, one per concurrent job', () => {
    const lanes = busyLanes(
      [
        record(),
        record({ startedAt: '2026-12-01T01:30:00Z', endedAt: '2026-12-01T03:00:00Z', result: 'JOB_FAILED' }),
        record({ startedAt: '2026-12-01T02:00:00Z', endedAt: '2026-12-01T02:30:00Z' }),
      ],
      'box',
      from,
      to,
    )
    expect(lanes.map((l) => l.bars.length)).toEqual([2, 1])
    expect(lanes[1].bars[0].failed).toBe(true)
    expect(lanes[0].bars[0].x).toBeCloseTo(1 / 24)
    expect(lanes[0].bars[0].width).toBeCloseTo(1 / 24)
  })

  it('leaves out other hosts, light stages and records outside the window', () => {
    const lanes = busyLanes(
      [record({ host: 'other' }), record({ stage: 'route' }), record({ startedAt: '2026-11-29T00:00:00Z', endedAt: '2026-11-29T01:00:00Z' }), record({ endedAt: 'bad' })],
      'box',
      from,
      to,
    )
    expect(lanes).toEqual([])
    expect(busyLanes([record()], 'box', to, from)).toEqual([])
  })

  it('clips to the window and keeps a minimum width', () => {
    const [lane] = busyLanes([record({ startedAt: '2026-11-30T23:00:00Z', endedAt: '2026-12-01T00:00:01Z' })], 'box', from, to)
    expect(lane.bars[0].x).toBe(0)
    expect(lane.bars[0].width).toBeCloseTo(0.004)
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
    expect(runsLight({ lastJobError: { code: 'host_missing', message: 'm' } })).toMatchObject({ tone: 'warning', label: 'Unknown' })
    expect(runsLight({})).toMatchObject({ tone: 'neutral' })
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
    // No queue is read without a station: the build says whether the Worker answered.
    const stationless = gist([{ url: 'u', repos: [], queueError: { code: 'host_missing', message: 'no station' } }])
    expect(workerLight(stationless)).toEqual({ tone: 'success', label: 'The Worker answered' })
    expect(workerLight({ ...stationless, nibfin: { ...stationless.nibfin, build: 'abcdef0123456789' } }).detail).toBe('build abcdef012345')
    expect(workerLight({ ...stationless, nibfin: { ...stationless.nibfin, buildError: { code: 'worker_error', message: 'down' } } })).toMatchObject({ tone: 'danger', detail: 'worker_error: down' })
    expect(workerLight(gist([], { code: 'worker_missing', message: 'none' }))).toMatchObject({ label: 'No Worker found', detail: 'worker_missing: none' })
    expect(workerLight(gist(undefined)).detail).toBeUndefined()
  })
})

describe('jobs as runs', () => {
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

describe('verification slots are not Runners', () => {
  const nh = { installed: true, service: 'active', link: { state: 'connected' }, slots: [], jobs: [], verification: { total: 2, busy: 1 } }

  it('gives one state per slot', () => {
    expect(verificationSlots(nh)?.states).toEqual(['busy', 'idle'])
    expect(verificationSlots({ ...nh, service: 'inactive' })?.states).toEqual(['offline', 'offline'])
    expect(verificationSlots({ ...nh, verification: undefined })).toBeUndefined()
  })

  it('never counts them as Runners', () => {
    const view = { host: { host: { describe: 'box', running: true }, memory: { totalKB: 1, availableKB: 1 }, providers: [], nibfinHost: nh } }
    expect(localRunners(view)).toMatchObject({ kind: 'slots', total: 0 })
    expect(noLocalRunner(view)).toBe(true)
  })
})
