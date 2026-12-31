// What the cards of the MCP App show, mapped from the result of the view
// tool that opened it: view_person, view_repo, view_hosts or view_delivered
// (Proposal R14.19, R14.20, R14.29). A number or part the tool did not answer is left out or named in a
// note, never shown as zero (Proposal R9.34). Nothing of this machine is
// included (Proposal R14.17).

import { englishText, type CardText } from '@/lib/card-text'
import { isPaused, needsYou, repairing } from '@/lib/person'
import { ownerRepo, type ApiError, type StatusIssue, type WorkerJob } from '@/lib/status'

import { deliveredCard, type DeliveredData } from './delivered'
import { manualOf, type ManualList } from './manual'

export type Rec = Record<string, unknown>

export const rec = (v: unknown): Rec => (v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Rec) : {})
export const list = <T = Rec>(v: unknown): T[] => (Array.isArray(v) ? (v as T[]) : [])
export const text = (v: unknown): string | undefined => (typeof v === 'string' ? v : undefined)
const num = (v: unknown): number | undefined => (typeof v === 'number' && Number.isFinite(v) ? v : undefined)

export type CardTool = 'view_person' | 'view_repo' | 'view_hosts' | 'view_delivered'

export interface CardCall {
  tool: CardTool
  args: Rec
}

// cardCall is the tool a card reads: the one that opened the view, with the
// same arguments except `labels`, the translation of the card's fixed text
// (Proposal R14.35). The view keeps that in memory and never sends it back,
// so the arguments of its own calls do not change. A view opened without one
// of the four view tools shows the user's own status.
export function cardCall(opening: { tool: string; args: Rec } | undefined): CardCall {
  const tool = opening?.tool
  if (tool !== 'view_person' && tool !== 'view_repo' && tool !== 'view_hosts' && tool !== 'view_delivered') return { tool: 'view_person', args: {} }
  const args = { ...opening!.args }
  delete args.labels
  return { tool, args }
}

// Need is why the card lists an Issue: it needs the user, or it is paused.
// The order here is the order within each of the card's two sections.
export type Need = 'choose' | 'pending' | 'paused' | 'failed'

const needOrder: Record<Need, number> = { choose: 0, pending: 1, paused: 2, failed: 3 }

// needLabel is the card's words for a Need.
export const needLabel = (need: Need, words: CardText = englishText): string => words.t(`need.${need}`)

export interface CardIssue {
  // repo is OWNER/REPO.
  repo: string
  // issue carries its finished jobs, and in repair.canAnswer whether the
  // user may answer a waiting choice.
  issue: StatusIssue
  // live are the Issue's running and queued jobs, running first. They are
  // kept apart from the finished ones: a queued job is not a run.
  live: WorkerJob[]
  // blockersComplete is false when not every blocker was returned.
  blockersComplete: boolean
  need?: Need
}

export type CardScope =
  | { kind: 'person'; user?: string }
  | { kind: 'repo'; repo: string }
  | { kind: 'hosts'; owner?: string }
  | { kind: 'delivered' }

export interface StageNumbers {
  open: number
  shape: number
  deliver: number
  done: number
  // other is the open Issues in none of those stages.
  other: number
}

export interface CardData {
  scope: CardScope
  stages?: StageNumbers
  stations?: { busy: number; total: number }
  // sharing is set when another account shares some of the stations' places;
  // its stations are the online ones the answer names, with the job limit of
  // the whole station where it gives one.
  sharing?: { stations: { name: string; limit?: number }[] }
  queued?: number
  // issues are all the Issues read; needs are those that need the user and
  // paused those that are paused, each in the order the card lists them. No
  // Issue is in both.
  issues: CardIssue[]
  needs: CardIssue[]
  paused: CardIssue[]
  // complete is false when some Issues, or what says that one needs the
  // user, were not read: an empty list then does not mean none.
  complete: boolean
  // jobs are the running and queued jobs of the stations, running first;
  // undefined when they were not read.
  jobs?: WorkerJob[]
  // notes name what was not read.
  notes: string[]
  // manual are the user's manual Issues, on the user's own status card only;
  // undefined when the Worker does not list them.
  manual?: ManualList
  // delivered is set on the delivered-trend card only.
  delivered?: DeliveredData
}

// maxRows is the most Issues, over both sections, or jobs a status card lists (Proposal R14.19).
export const maxRows = 5

const sameRepo = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()

const runningFirst = (jobs: WorkerJob[]) =>
  [...jobs].sort((a, b) => Number(b.state === 'running') - Number(a.state === 'running'))

export const errorWords = (e: unknown) => {
  const v = e as ApiError
  return `${v.code}: ${v.message}`
}

const writing = new Set(['WRITE', 'MAINTAIN', 'ADMIN'])

// canAnswer is whether permission allows answering a waiting choice, which
// needs write or higher (Proposal R9.56).
export function canAnswer(permission: unknown): boolean {
  return typeof permission === 'string' && writing.has(permission.toUpperCase())
}

function needOf(issue: StatusIssue, latestRun: unknown): Need | undefined {
  if (needsYou(issue)) return issue.repair?.state === 'choose' ? 'choose' : 'pending'
  // A paused Issue is listed as paused, also when its newest Job failed.
  if (isPaused(issue)) return 'paused'
  return latestRun === 'failed' && !repairing(issue) ? 'failed' : undefined
}

interface Repository {
  repo: string
  permission: unknown
  issues: StatusIssue[] | null
}

interface Issues {
  issues: CardIssue[]
  needs: CardIssue[]
  paused: CardIssue[]
  complete: boolean
  notes: string[]
}

// issuesOf joins the Issues of the repositories with the summary of each,
// matched by repository and number, and with the live jobs.
function issuesOf(repos: Repository[], result: Rec, words: CardText): Issues {
  const live = list<WorkerJob>(result.liveJobs)
  const summaries = list<Rec>(rec(result.summary).issues)
  const issues: CardIssue[] = []
  const notes: string[] = []
  let jobsUnread = false
  let recordsUnread: ApiError | undefined
  for (const r of repos) {
    if (!r.issues) {
      notes.push(words.t('note.repoUnread', { repo: r.repo }))
      continue
    }
    for (const is of r.issues) {
      const summary = summaries.find((s) => s.number === is.number && sameRepo(text(s.repo) ?? r.repo, r.repo))
      if (summary?.latestRun === null || is.jobsError) jobsUnread = true
      recordsUnread ??= is.pending ? is.pendingCommentError : undefined
      const need = needOf(is, summary?.latestRun)
      issues.push({
        repo: r.repo,
        issue: is.repair ? { ...is, repair: { ...is.repair, canAnswer: canAnswer(r.permission) } } : is,
        live: runningFirst(live.filter((j) => j.issue === is.number && sameRepo(j.repo, r.repo))),
        blockersComplete: summary?.blockedByComplete !== false,
        ...(need ? { need } : {}),
      })
    }
  }
  const ordered = issues
    .filter((i) => i.need)
    .sort((a, b) => needOrder[a.need!] - needOrder[b.need!] || a.repo.localeCompare(b.repo, 'en', { sensitivity: 'base' }) || a.issue.number - b.issue.number)
  const needs = ordered.filter((i) => i.need !== 'paused')
  const paused = ordered.filter((i) => i.need === 'paused')
  const complete = notes.length === 0 && !jobsUnread
  if (jobsUnread) notes.push(words.t('note.jobsUnread'))
  if (recordsUnread) notes.push(words.t('note.recordsUnread', { error: errorWords(recordsUnread) }))
  return { issues, needs, paused, complete, notes }
}

// stagesOf are the open Issues by stage, when the summary gives them.
function stagesOf(summary: Rec): StageNumbers | undefined {
  const open = num(summary.open)
  const stages = rec(summary.stages)
  const shape = num(stages.shape)
  const deliver = num(stages.deliver)
  const done = num(stages.done)
  if (open === undefined || shape === undefined || deliver === undefined || done === undefined) return undefined
  return { open, shape, deliver, done, other: Math.max(0, open - shape - deliver - done) }
}

function stationsOf(shared: unknown): { busy: number; total: number } | undefined {
  const busy = num(rec(shared).busy)
  const total = num(rec(shared).total)
  return busy === undefined || total === undefined ? undefined : { busy, total }
}

// sharingOf reads whether places are shared from counts, the answer's numbers
// over its stations, and from hosts, its station list. Only the value true
// counts.
function sharingOf(counts: unknown, hosts?: unknown): Pick<CardData, 'sharing'> {
  const stations = list(hosts).flatMap((h) => {
    const { name, online, sharesPlaces, jobLimit } = rec(h)
    if (online !== true || sharesPlaces !== true || typeof name !== 'string' || !name) return []
    const limit = num(jobLimit)
    return [{ name, ...(limit !== undefined && limit >= 0 ? { limit } : {}) }]
  })
  return stations.length > 0 || rec(counts).sharesPlaces === true ? { sharing: { stations } } : {}
}

function numbers(summary: Rec, shared: unknown, queued: unknown): Pick<CardData, 'stages' | 'stations' | 'queued'> {
  const stages = stagesOf(summary)
  const stations = stationsOf(shared)
  const q = num(queued)
  return { ...(stages ? { stages } : {}), ...(stations ? { stations } : {}), ...(q !== undefined ? { queued: q } : {}) }
}

// withIssues adds the notes of a read that lists Issues.
function withIssues(card: Omit<CardData, 'issues' | 'needs' | 'paused' | 'complete'>, found: Issues, result: Rec, words: CardText): CardData {
  const notes = [
    ...card.notes,
    ...(result.issuesError ? [words.t('note.issuesFailed', { error: errorWords(result.issuesError) })] : []),
    ...(result.truncated === true ? [words.t('note.truncated')] : []),
    ...found.notes,
  ]
  return { ...card, ...found, notes, complete: found.complete && !result.issuesError && result.truncated !== true }
}

function personCard(result: Rec, words: CardText): CardData {
  const summary = rec(result.summary)
  const user = text(result.user)
  const repos = list<Repository>(result.repos)
  const { manual, notes } = manualOf(result, words)
  return withIssues(
    { scope: { kind: 'person', ...(user ? { user } : {}) }, ...numbers(summary, summary.stations, undefined), ...sharingOf(summary.stations), ...(manual ? { manual } : {}), notes },
    issuesOf(repos, result, words),
    result,
    words,
  )
}

function repoCard(result: Rec, args: Rec, words: CardText): CardData {
  const repo = ownerRepo(text(result.repo) ?? text(args.repo) ?? '')
  const worker = rec(rec(result.health).worker)
  const queue = rec(worker.queue)
  const found = issuesOf(
    [{ repo, permission: result.permission, issues: Array.isArray(result.issues) ? (result.issues as StatusIssue[]) : null }],
    result,
    words,
  )
  // An error of the whole read already says why no Issue is listed.
  if (result.issuesError) found.notes = []
  return withIssues(
    {
      scope: { kind: 'repo', repo },
      ...numbers(rec(result.summary), queue.shared, queue.queued),
      ...sharingOf(queue),
      notes: [
        ...(worker.answered === false && worker.error ? [words.t('note.queueUnread', { error: errorWords(worker.error) })] : []),
        ...(result.lastJobError ? [words.t('note.lastJob', { error: errorWords(result.lastJobError) })] : []),
      ],
    },
    found,
    result,
    words,
  )
}

function hostsCard(result: Rec, args: Rec, words: CardText): CardData {
  const owner = text(result.owner) ?? text(args.org)
  const queue = rec(result.queue)
  const jobs = Array.isArray(result.jobs) ? runningFirst(result.jobs as WorkerJob[]) : undefined
  const errors = [
    [result.statusError, 'note.stations'],
    [result.queueError, 'note.queueUnread'],
    [result.jobsError, 'note.someJobs'],
  ] as const
  const notes = errors.filter(([e]) => e).map(([e, key]) => words.t(key, { error: errorWords(e) }))
  if (!jobs && notes.length === 0) notes.push(words.t('note.runningUnread'))
  return {
    scope: { kind: 'hosts', ...(owner ? { owner } : {}) },
    ...numbers({}, queue.shared, queue.queued),
    ...sharingOf(queue, result.hosts),
    issues: [],
    needs: [],
    paused: [],
    complete: true,
    ...(jobs ? { jobs } : {}),
    notes,
  }
}

// cardData maps the result of tool, called with args. The notes it writes
// are in the language of text.
export function cardData(tool: CardTool, result: Rec, args: Rec, words: CardText = englishText): CardData {
  if (tool === 'view_repo') return repoCard(result, args, words)
  if (tool === 'view_hosts') return hostsCard(result, args, words)
  if (tool === 'view_delivered') return { scope: { kind: 'delivered' }, issues: [], needs: [], paused: [], ...deliveredCard(result, args, new Date(), words) }
  return personCard(result, words)
}
