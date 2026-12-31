// Pure logic of what status reads from nibfin-host and the Nibfin Worker
// (Proposal R5.43–R5.50, R5.90, R9.1–R9.5, R9.17, R9.18): the words of a
// queued or running job's waiting reason, this station's concurrent jobs, the
// number of jobs running at once over time from the Worker's records, the
// repository view's three health lights and the onboarding choice.

import type {
  ApiError,
  HostJob,
  HostReport,
  IssueJob,
  LatestImage,
  NibfinHostReport,
  NibfinReport,
  RepoView,
  Run,
  WorkerRecord,
  WorkerReport,
} from '@/lib/status'
import { englishText, stageWord, waitingWord, type CardText } from '@/lib/card-text'
import { staticStrings } from '@/lib/card-strings'
import { formatTime } from '@/lib/utils'

// withNibfinHost is view with the nibfin-host report nibfin-host pushed.
export function withNibfinHost<T extends { host: HostReport }>(view: T, nibfinHost: NibfinHostReport): T {
  return { ...view, host: { ...view.host, nibfinHost } }
}

// waitingWords says why a job waits, in words the CLI uses too
// (internal/cmd/status_worker.go); a code without words, as a later Worker
// may send, is shown as it is. The words are in the string table of the
// in-chat cards, which show them in the user's language.
export function waitingWords(code: string, text: CardText = englishText): string {
  return waitingWord(text, code)
}

// A job whose Issue someone else closed while it ran ends with the result
// ISSUE_CLOSED. It stopped, it did not fail (Proposal R4.58, R9.76).
export const issueClosedWords = staticStrings['job.closed']

// stoppedByClose reports whether a job's result is that neutral stop.
export function stoppedByClose(result: string | undefined): boolean {
  return result === 'ISSUE_CLOSED'
}

// uncountedStages take none of the station's concurrent jobs: route and
// finish run no agent, and verification runs have their own count. The
// stages are listed here because the Worker's records carry no field saying
// whether a job ran an agent; a stage not listed counts as an agent job.
const uncountedStages = new Set(['route', 'finish', 'verify'])

// RingState is what one job place of the station does.
export type RingState = 'idle' | 'busy' | 'offline'

// online reports whether nibfin-host runs and is connected to its Worker.
export function hostOnline(nh: NibfinHostReport): boolean {
  const active = nh.service === 'active' || nh.service === 'activating' || nh.service === 'reloading'
  return active && nh.link?.state === 'connected'
}

// StationJobs are the station's concurrent jobs, which all its providers
// share (Proposal R5.79): the count, whether it is automatic, how many are
// busy as reported (more than the total after the count was lowered below
// the running jobs), the running agent jobs in start order and how many agent
// jobs wait for a free place.
export interface StationJobs {
  total: number
  busy: number
  auto: boolean
  online: boolean
  jobs: HostJob[]
  waiting: number
}

// stationJobs reads them. A report without the shared count is a station
// without a provider.
export function stationJobs(nh: NibfinHostReport): StationJobs {
  const jobs = (nh.jobs ?? [])
    .filter((j) => j.state === 'running' && !uncountedStages.has(j.stage))
    .sort((a, b) => Date.parse(a.startedAt) - Date.parse(b.startedAt))
  const waiting = (nh.waitingJobs ?? []).filter((j) => !uncountedStages.has(j.stage)).length
  return { total: nh.shared?.total ?? 0, busy: nh.shared?.busy ?? 0, auto: nh.jobsAuto === true, online: hostOnline(nh), jobs, waiting }
}

// sharesStationPlaces is whether another account shares the places of this
// machine's station, as a Worker read with its host key says. An admin's answer
// can list another member's station of the same name, so where both the
// station's owner and the user are known they must be the same account.
export function sharesStationPlaces(view: { nibfin?: NibfinReport; host: HostReport; user?: string }): boolean {
  const n = view.nibfin
  const name = view.host.nibfinHost?.name
  if (n?.source !== 'host' || !name) return false
  const user = view.user?.toLowerCase()
  return (n.workers ?? []).some((w) =>
    (w.hosts ?? []).some((h) => h.online && h.sharesPlaces === true && h.name === name && (!h.login || !user || h.login.toLowerCase() === user)),
  )
}

// sharedPlacesWords says that another account shares a station's places.
export const sharedPlacesWords = 'Places shared with another account.'

// jobStates is one state per concurrent job, the busy ones first; every one
// is offline on a station that is not online.
export function jobStates(total: number, busy: number, online: boolean): RingState[] {
  return Array.from({ length: total }, (_, i): RingState => (!online ? 'offline' : i < busy ? 'busy' : 'idle'))
}

// VerificationSlots are this host's verification slots, which are apart from
// the concurrent jobs: the counts nibfin-host reports and one state per slot.
export interface VerificationSlots {
  total: number
  busy: number
  online: boolean
  states: RingState[]
}

// verificationSlots reads them; undefined when nibfin-host reports none. A
// host that is not online has every slot offline.
export function verificationSlots(nh: NibfinHostReport): VerificationSlots | undefined {
  const v = nh.verification
  if (!v) return undefined
  const online = hostOnline(nh)
  return { total: v.total, busy: v.busy, online, states: jobStates(v.total, v.busy, online) }
}

// LocalStation is this host's state for the Station view and the person
// view's Station tile: absent (no nibfin-host here), unknown (the host could
// not be read; error says why) or the station's concurrent jobs.
export type LocalStation =
  | { kind: 'absent' }
  | { kind: 'unknown'; error?: ApiError }
  | { kind: 'station'; total: number; busy: number; online: boolean; error?: ApiError }

// localStation reads this host's nibfin-host state. An unknown host is never
// reported as one without a station.
export function localStation(view: { nibfin?: NibfinReport; host: HostReport }): LocalStation {
  const n = view.nibfin
  const nh = view.host.nibfinHost
  if (n?.host === 'unknown') return { kind: 'unknown', error: n.hostError ?? nh?.error }
  if (n?.host === 'absent' || !nh || nh.installed === false) return { kind: 'absent' }
  if (nh.installed === null) return { kind: 'unknown', error: nh.error }
  const { total, busy, online } = stationJobs(nh)
  return { kind: 'station', total, busy, online, ...(nh.error ? { error: nh.error } : {}) }
}

// noLocalStation is whether this host has no station (R9.18): no nibfin-host
// here, or one with no concurrent job. An unknown host is not "no station":
// the guide does not open for it.
export function noLocalStation(view: { nibfin?: NibfinReport; host: HostReport }): boolean {
  const l = localStation(view)
  return l.kind === 'absent' || (l.kind === 'station' && l.total === 0)
}

// hostWorker is the report of this host's default connection: the host
// source's first.
export function hostWorker(n: NibfinReport | undefined): WorkerReport | undefined {
  return n?.source === 'host' ? n.workers?.[0] : undefined
}

// recordsNote says why the last 24 hours have no records: the gist source
// reads none, or the Worker's status could not be read.
export function recordsNote(n: NibfinReport | undefined): ApiError | undefined {
  const w = n?.workers?.[0]
  if (!n || n.source !== 'host') {
    return w?.statusError ?? { code: 'host_missing', message: n?.note ?? 'the Nibfin job records need this host’s nibfin-host' }
  }
  return w?.statusError
}

// ConcurrencyStep is a period of the window during which count jobs ran at
// once, from and to in milliseconds.
export interface ConcurrencyStep {
  from: number
  to: number
  count: number
}

// Concurrency is the number of jobs running at once over the window: periods
// that follow each other without a gap, the most that ran at once and when it
// first did (absent when no job ran).
export interface Concurrency {
  steps: ConcurrencyStep[]
  peak: number
  peakAt?: number
}

// concurrency counts this station's agent jobs running at once: the Worker's
// records of its finished jobs, and the running jobs from their start until
// the end of the window. A job that ends as another starts does not overlap
// it.
export function concurrency(
  records: readonly WorkerRecord[],
  running: readonly HostJob[],
  hostName: string | undefined,
  from: string,
  to: string,
): Concurrency {
  const f = Date.parse(from)
  const t = Date.parse(to)
  if (!(t > f)) return { steps: [], peak: 0 }
  const periods = [
    ...records.filter((r) => r.host === hostName && !uncountedStages.has(r.stage)).map((r) => [Date.parse(r.startedAt), Date.parse(r.endedAt)]),
    ...running.filter((j) => !uncountedStages.has(j.stage)).map((j) => [Date.parse(j.startedAt), t]),
  ]
  const changes: [number, number][] = []
  for (const [start, end] of periods) {
    const s = Math.max(start, f)
    const e = Math.min(end, t)
    if (e > s) changes.push([s, 1], [e, -1])
  }
  changes.sort((a, b) => a[0] - b[0] || a[1] - b[1])
  const out: Concurrency = { steps: [], peak: 0 }
  let at = f
  let count = 0
  const close = (until: number) => {
    if (until <= at) return
    const last = out.steps.at(-1)
    if (last && last.count === count) last.to = until
    else out.steps.push({ from: at, to: until, count })
    if (count > out.peak) {
      out.peak = count
      out.peakAt = at
    }
    at = until
  }
  for (const [when, change] of changes) {
    close(when)
    count += change
  }
  close(t)
  return out
}

// Light is one health light of the repository view: its tone and its
// label, which says what the colour says.
export interface Light {
  tone: 'neutral' | 'success' | 'warning' | 'danger'
  label: string
  detail?: string
}

// runsLight is how Nibfin's latest job of the repository ended (R5.49), from
// the Worker's last record: succeeded, failed, or neutral when it stopped
// because its Issue was closed.
export function runsLight(view: Pick<RepoView, 'lastJob' | 'lastJobError'>): Light {
  const j = view.lastJob
  if (j) {
    // A verify job has neither an Issue nor a commit, so the repository names it.
    const subject = j.issue ? `#${j.issue}` : j.sha ? 'a commit' : j.repo
    if (stoppedByClose(j.result)) return { tone: 'neutral', label: issueClosedWords, detail: `${j.stage} of ${subject}` }
    return j.result === 'success'
      ? { tone: 'success', label: 'The latest job succeeded', detail: `${j.stage} of ${subject}` }
      : { tone: 'danger', label: 'The latest job failed', detail: `${j.stage} of ${subject}: ${j.result}` }
  }
  if (view.lastJobError) return { tone: 'warning', label: 'Unknown', detail: `${view.lastJobError.code}: ${view.lastJobError.message}` }
  return { tone: 'neutral', label: 'No job in the last 24 hours' }
}

// imageLight compares this host's nibfin-host image with the latest one.
export function imageLight(view: { nibfin?: NibfinReport; host: HostReport }, latest: LatestImage | undefined): Light {
  const local = localStation(view)
  if (local.kind === 'absent') return { tone: 'neutral', label: 'No local station', detail: 'gh nibfin station add sets up nibfin-host' }
  if (local.kind === 'unknown') {
    return { tone: 'warning', label: 'Unknown', ...(local.error ? { detail: `${local.error.code}: ${local.error.message}` } : {}) }
  }
  const ref = view.host.nibfinHost?.image
  if (!ref) return { tone: 'warning', label: 'Unknown', detail: 'nibfin-host names no image' }
  if (!latest?.ref) return { tone: 'neutral', label: 'Latest not read', detail: ref }
  return ref === latest.ref
    ? { tone: 'success', label: 'Latest image', detail: ref }
    : { tone: 'warning', label: 'Not the latest image', detail: 'gh nibfin upgrade moves nibfin-host to it' }
}

// workerLight is the connection to the Worker: nibfin-host's link on the
// host source, whether the Worker answered on the gist source, which its build
// tells.
export function workerLight(view: { nibfin?: NibfinReport; host: HostReport }): Light {
  const n = view.nibfin
  if (n?.source === 'host') {
    const link = view.host.nibfinHost?.link
    if (!link) return { tone: 'warning', label: 'Not connected', detail: `nibfin-host is ${view.host.nibfinHost?.service ?? 'not running'}` }
    if (link.state === 'connected') return { tone: 'success', label: 'Connected', ...(link.since ? { detail: `since ${formatTime(link.since)}` } : {}) }
    if (link.state === 'key-refused') return { tone: 'danger', label: 'Host key refused', detail: 'gh nibfin station add checks the station in again' }
    return { tone: 'warning', label: 'Connecting', ...(link.since ? { detail: `since ${formatTime(link.since)}` } : {}) }
  }
  if (!n?.workers?.length) return { tone: 'danger', label: 'No Worker found', ...(n?.error ? { detail: `${n.error.code}: ${n.error.message}` } : {}) }
  if (n.buildError) return { tone: 'danger', label: 'The Worker did not answer', detail: `${n.buildError.code}: ${n.buildError.message}` }
  return { tone: 'success', label: 'The Worker answered', ...(n.build ? { detail: `build ${n.build.slice(0, 12)}` } : {}) }
}

// jobRun is a Nibfin job as a run of the Issue's run strip and history: a
// done record concludes success, stopped (its Issue was closed while it ran)
// or failure, a held job fails with its code and keeps its reason, a running
// job runs. jobId opens the local log of this host's jobs.
export function jobRun(job: IssueJob, repo: string, text: CardText = englishText): Run {
  // A job without a start time comes from the Worker's queue, not from this
  // host: it has only its station, if the Worker named one.
  const here = job.state !== 'done' && job.startedAt !== undefined
  const where = here ? 'on this host' : job.host ? text.t('job.on', { host: job.host }) : ''
  const stopped = job.state === 'done' && stoppedByClose(job.result)
  const ended = stopped ? 'stopped' : job.state === 'done' && job.result === 'success' ? 'success' : 'failure'
  const held = job.code ? `held ${job.code}` : 'held'
  const outcome = job.state === 'done' ? (stopped ? text.t('job.closed') : job.result) : job.state === 'held' ? held : undefined
  const name = [stageWord(text, job.stage), outcome, where].filter(Boolean).join(' · ')
  return {
    repo,
    name,
    workflow: 'Nibfin',
    status: job.state === 'done' ? 'completed' : job.state,
    conclusion: job.state === 'running' ? null : ended,
    createdAt: job.startedAt ?? '',
    url: '',
    ...(job.id ? { jobId: job.id } : {}),
    ...(job.state === 'held' && job.reason ? { reason: job.reason } : {}),
  }
}
