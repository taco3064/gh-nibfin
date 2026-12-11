// Pure logic of what status reads from nibfin-host and the Nibfin Worker
// (Proposal R5.43–R5.50, R5.90, R9.1–R9.5, R9.17, R9.18): the words of a
// queued or running job's waiting reason, this host's nibfin-host slots as
// Runner cards, the 24-hour busy lanes from the Worker's records, the
// repository view's three health lights, the local Runner counts and the
// onboarding choice.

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
import { formatTime } from '@/lib/utils'

// withNibfinHost is view with the nibfin-host report nibfin-host pushed.
export function withNibfinHost<T extends { host: HostReport }>(view: T, nibfinHost: NibfinHostReport): T {
  return { ...view, host: { ...view.host, nibfinHost } }
}

// waitingTexts is a Worker's waiting codes in words; the CLI uses the same
// ones (internal/cmd/status_worker.go).
const waitingTexts: Record<string, string> = {
  EARLIER_JOB: 'waits for an earlier job of the same Issue or commit',
  NO_HOST: 'waits for a station that may run it to connect',
  NO_FREE_SLOT: 'waits for a free job on a connected station',
  HOST_OFFLINE: 'waits for this station to come back, or to be taken back after the offline limit',
  NEXT_EVENT: 'starts with the next event the Worker handles',
}

// waitingWords says why a job waits; a code without words, as a later Worker
// may send, is shown as it is.
export function waitingWords(code: string): string {
  return Object.hasOwn(waitingTexts, code) ? waitingTexts[code] : code
}

// lightStages are the stages that run no agent and use no slot.
const lightStages = new Set(['route', 'finish'])

// RunnerCard is one slot of this host's nibfin-host. job is the agent job
// the slot runs while busy.
export interface RunnerCard {
  provider: string
  // n numbers the provider's slots from 1.
  n: number
  state: 'idle' | 'busy' | 'offline'
  job?: HostJob
}

// online reports whether nibfin-host runs and is connected to its Worker.
export function hostOnline(nh: NibfinHostReport): boolean {
  const active = nh.service === 'active' || nh.service === 'activating' || nh.service === 'reloading'
  return active && nh.link?.state === 'connected'
}

// runnerCards are one card per slot, per provider in settings order. A
// provider's busy slots come first and carry its running agent jobs in
// start order; a service that is not active, or a link that is not
// connected, makes every slot offline.
export function runnerCards(nh: NibfinHostReport): RunnerCard[] {
  const online = hostOnline(nh)
  const out: RunnerCard[] = []
  for (const s of nh.slots ?? []) {
    const jobs = (nh.jobs ?? [])
      .filter((j) => j.provider === s.provider && j.state === 'running' && !lightStages.has(j.stage))
      .sort((a, b) => Date.parse(a.startedAt) - Date.parse(b.startedAt))
    const busy = Math.min(s.total, Math.max(s.busy, jobs.length))
    for (let i = 0; i < s.total; i++) {
      const card: RunnerCard = { provider: s.provider, n: i + 1, state: !online ? 'offline' : i < busy ? 'busy' : 'idle' }
      if (online && i < busy && jobs[i]) card.job = jobs[i]
      out.push(card)
    }
  }
  return out
}

// VerificationSlots are this host's verification slots, which are apart from
// Runners: the counts nibfin-host reports and one state per slot.
export interface VerificationSlots {
  total: number
  busy: number
  online: boolean
  states: RunnerCard['state'][]
}

// verificationSlots reads them; undefined when nibfin-host reports none. A
// host that is not online has every slot offline.
export function verificationSlots(nh: NibfinHostReport): VerificationSlots | undefined {
  const v = nh.verification
  if (!v) return undefined
  const online = hostOnline(nh)
  const states = Array.from({ length: v.total }, (_, i): RunnerCard['state'] => (!online ? 'offline' : i < v.busy ? 'busy' : 'idle'))
  return { total: v.total, busy: v.busy, online, states }
}

// LocalRunners is this host's state for the Runner view and the person
// view's Runners tile: absent (no nibfin-host here), unknown (the host
// could not be read; error says why) or the slot counts.
export type LocalRunners =
  | { kind: 'absent' }
  | { kind: 'unknown'; error?: ApiError }
  | { kind: 'slots'; total: number; online: number; busy: number; error?: ApiError }

// localRunners reads this host's nibfin-host state. An unknown host is
// never reported as one without Runners.
export function localRunners(view: { nibfin?: NibfinReport; host: HostReport }): LocalRunners {
  const n = view.nibfin
  const nh = view.host.nibfinHost
  if (n?.host === 'unknown') return { kind: 'unknown', error: n.hostError ?? nh?.error }
  if (n?.host === 'absent' || !nh || nh.installed === false) return { kind: 'absent' }
  if (nh.installed === null) return { kind: 'unknown', error: nh.error }
  const cards = runnerCards(nh)
  return {
    kind: 'slots',
    total: cards.length,
    online: cards.filter((c) => c.state !== 'offline').length,
    busy: cards.filter((c) => c.state === 'busy').length,
    ...(nh.error ? { error: nh.error } : {}),
  }
}

// noLocalRunner is whether this host has no Runner (R9.18): no nibfin-host
// here, or one with no slot. An unknown host is not "no
// Runner": the guide does not open for it.
export function noLocalRunner(view: { nibfin?: NibfinReport; host: HostReport }): boolean {
  const l = localRunners(view)
  return l.kind === 'absent' || (l.kind === 'slots' && l.total === 0)
}

// hostWorker is the report of this host's default connection: the host
// source's first.
export function hostWorker(n: NibfinReport | undefined): WorkerReport | undefined {
  return n?.source === 'host' ? n.workers?.[0] : undefined
}

// recordsNote says why the busy lanes have no records: the gist source
// reads none, or the Worker's status could not be read.
export function recordsNote(n: NibfinReport | undefined): ApiError | undefined {
  const w = n?.workers?.[0]
  if (!n || n.source !== 'host') {
    return w?.statusError ?? { code: 'host_missing', message: n?.note ?? 'the Nibfin job records need this host’s nibfin-host' }
  }
  return w?.statusError
}

// LaneBar is one record on a lane, as fractions of the window.
export interface LaneBar {
  x: number
  width: number
  failed: boolean
  record: WorkerRecord
}

// Lane is one row of the busy timeline: periods that do not overlap.
export interface Lane {
  bars: LaneBar[]
}

// busyLanes packs this host's agent job records of the window into lanes,
// one lane per concurrent job: a record goes into the first lane whose last
// period ended before it started. Records of other hosts and of the light
// stages are left out.
export function busyLanes(records: readonly WorkerRecord[], hostName: string | undefined, from: string, to: string, minWidth = 0.004): Lane[] {
  const f = Date.parse(from)
  const t = Date.parse(to)
  const span = t - f
  if (!(span > 0)) return []
  const mine = records
    .filter((r) => r.host === hostName && !lightStages.has(r.stage))
    .map((r) => ({ r, s: Math.max(Date.parse(r.startedAt), f), e: Math.min(Date.parse(r.endedAt), t) }))
    .filter((x) => !Number.isNaN(x.s) && !Number.isNaN(x.e) && x.e >= x.s && x.e > f && x.s < t)
    .sort((a, b) => a.s - b.s)
  const ends: number[] = []
  const lanes: Lane[] = []
  for (const x of mine) {
    let i = ends.findIndex((end) => end <= x.s)
    if (i < 0) {
      i = lanes.length
      lanes.push({ bars: [] })
      ends.push(0)
    }
    ends[i] = x.e
    const left = (x.s - f) / span
    const width = Math.max((x.e - x.s) / span, minWidth)
    lanes[i].bars.push({ x: left, width: Math.min(width, 1 - left), failed: x.r.result !== 'success', record: x.r })
  }
  return lanes
}

// Light is one health light of the repository view: its tone and its
// label, which says what the colour says.
export interface Light {
  tone: 'neutral' | 'success' | 'warning' | 'danger'
  label: string
  detail?: string
}

// runsLight is whether Nibfin's latest job of the repository ran
// successfully (R5.49), from the Worker's last record.
export function runsLight(view: Pick<RepoView, 'lastJob' | 'lastJobError'>): Light {
  const j = view.lastJob
  if (j) {
    const subject = j.issue ? `#${j.issue}` : 'a commit'
    return j.result === 'success'
      ? { tone: 'success', label: 'The latest job succeeded', detail: `${j.stage} of ${subject}` }
      : { tone: 'danger', label: 'The latest job failed', detail: `${j.stage} of ${subject}: ${j.result}` }
  }
  if (view.lastJobError) return { tone: 'warning', label: 'Unknown', detail: `${view.lastJobError.code}: ${view.lastJobError.message}` }
  return { tone: 'neutral', label: 'No job in the last 24 hours' }
}

// imageLight compares this host's nibfin-host image with the latest one.
export function imageLight(view: { nibfin?: NibfinReport; host: HostReport }, latest: LatestImage | undefined): Light {
  const local = localRunners(view)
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
// host source, whether the Worker answered on the gist source, where no queue
// is read and its build tells.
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
// done record concludes success or failure, a held job fails with its
// code, a running job runs. jobId opens the local log of this host's jobs.
export function jobRun(job: IssueJob, repo: string): Run {
  const where = job.state === 'done' ? (job.host ? `on ${job.host}` : '') : 'on this host'
  const outcome = job.state === 'done' ? job.result : job.state === 'held' ? `held${job.code ? ` ${job.code}` : ''}` : undefined
  const name = [job.stage, outcome, where].filter(Boolean).join(' · ')
  return {
    repo,
    name,
    workflow: 'Nibfin',
    status: job.state === 'done' ? 'completed' : job.state,
    conclusion: job.state === 'running' ? null : job.state === 'done' && job.result === 'success' ? 'success' : 'failure',
    createdAt: job.startedAt,
    url: '',
    ...(job.id ? { jobId: job.id } : {}),
  }
}
