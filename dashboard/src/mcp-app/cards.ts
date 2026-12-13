// What the cards of the MCP App show, mapped from the result of the view
// tool that opened it: view_person, view_repo, view_hosts or view_delivered
// (Proposal R14.19, R14.20, R14.29). A number or part the tool did not answer is left out or named in a
// note, never shown as zero (Proposal R9.34). Nothing of this machine is
// included (Proposal R14.17).

import { needsYou, repairing } from '@/lib/person'
import { ownerRepo, type ApiError, type StatusIssue, type WorkerJob } from '@/lib/status'

import { deliveredCard, type DeliveredData } from './delivered'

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
// same arguments. A view opened without one of the four view tools shows
// the user's own status.
export function cardCall(opening: { tool: string; args: Rec } | undefined): CardCall {
  const tool = opening?.tool
  return tool === 'view_person' || tool === 'view_repo' || tool === 'view_hosts' || tool === 'view_delivered'
    ? { tool, args: opening!.args }
    : { tool: 'view_person', args: {} }
}

// Need is why an Issue waits on the user, in the order the card lists them.
export type Need = 'choose' | 'pending' | 'paused' | 'failed'

const needOrder: Record<Need, number> = { choose: 0, pending: 1, paused: 2, failed: 3 }

export const needLabels: Record<Need, string> = {
  choose: 'Waiting for your choice',
  pending: 'Pending',
  paused: 'Paused',
  failed: 'Newest Job failed',
}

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
  queued?: number
  // issues are all the Issues read; needs are those that wait on the user,
  // in the order the card lists them.
  issues: CardIssue[]
  needs: CardIssue[]
  // complete is false when some Issues, or what says that one needs the
  // user, were not read: an empty list then does not mean none.
  complete: boolean
  // jobs are the running and queued jobs of the stations, running first;
  // undefined when they were not read.
  jobs?: WorkerJob[]
  // notes name what was not read.
  notes: string[]
  // delivered is set on the delivered-trend card only.
  delivered?: DeliveredData
}

// maxRows is the most Issues or jobs a status card lists (Proposal R14.19).
export const maxRows = 5

const sameRepo = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()

const runningFirst = (jobs: WorkerJob[]) =>
  [...jobs].sort((a, b) => Number(b.state === 'running') - Number(a.state === 'running'))

const errorWords = (e: unknown) => {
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
  const failed = latestRun === 'failed' && !repairing(issue)
  if (!needsYou(issue) && !failed) return undefined
  if (issue.pending && !repairing(issue)) return issue.repair?.state === 'choose' ? 'choose' : 'pending'
  return issue.pause ? 'paused' : 'failed'
}

interface Repository {
  repo: string
  permission: unknown
  issues: StatusIssue[] | null
}

interface Issues {
  issues: CardIssue[]
  needs: CardIssue[]
  complete: boolean
  notes: string[]
}

// issuesOf joins the Issues of the repositories with the summary of each,
// matched by repository and number, and with the live jobs.
function issuesOf(repos: Repository[], result: Rec): Issues {
  const live = list<WorkerJob>(result.liveJobs)
  const summaries = list<Rec>(rec(result.summary).issues)
  const issues: CardIssue[] = []
  const notes: string[] = []
  let jobsUnread = false
  let recordsUnread: ApiError | undefined
  for (const r of repos) {
    if (!r.issues) {
      notes.push(`The Issues of ${r.repo} were not read.`)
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
  const needs = issues
    .filter((i) => i.need)
    .sort((a, b) => needOrder[a.need!] - needOrder[b.need!] || a.repo.localeCompare(b.repo, 'en', { sensitivity: 'base' }) || a.issue.number - b.issue.number)
  const complete = notes.length === 0 && !jobsUnread
  if (jobsUnread) notes.push('The Jobs of some Issues were not read, so a failed Job may be missing here.')
  if (recordsUnread) notes.push(`Some repair records could not be read: ${errorWords(recordsUnread)}`)
  return { issues, needs, complete, notes }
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

function numbers(summary: Rec, shared: unknown, queued: unknown): Pick<CardData, 'stages' | 'stations' | 'queued'> {
  const stages = stagesOf(summary)
  const stations = stationsOf(shared)
  const q = num(queued)
  return { ...(stages ? { stages } : {}), ...(stations ? { stations } : {}), ...(q !== undefined ? { queued: q } : {}) }
}

// withIssues adds the notes of a read that lists Issues.
function withIssues(card: Omit<CardData, 'issues' | 'needs' | 'complete'>, found: Issues, result: Rec): CardData {
  const notes = [
    ...card.notes,
    ...(result.issuesError ? [`Issues could not be read: ${errorWords(result.issuesError)}`] : []),
    ...(result.truncated === true ? ['The list may be incomplete: not every Issue was read.'] : []),
    ...found.notes,
  ]
  return { ...card, ...found, notes, complete: found.complete && !result.issuesError && result.truncated !== true }
}

function personCard(result: Rec): CardData {
  const summary = rec(result.summary)
  const user = text(result.user)
  const repos = list<Repository>(result.repos)
  return withIssues(
    { scope: { kind: 'person', ...(user ? { user } : {}) }, ...numbers(summary, summary.stations, undefined), notes: [] },
    issuesOf(repos, result),
    result,
  )
}

function repoCard(result: Rec, args: Rec): CardData {
  const repo = ownerRepo(text(result.repo) ?? text(args.repo) ?? '')
  const worker = rec(rec(result.health).worker)
  const queue = rec(worker.queue)
  const found = issuesOf(
    [{ repo, permission: result.permission, issues: Array.isArray(result.issues) ? (result.issues as StatusIssue[]) : null }],
    result,
  )
  // An error of the whole read already says why no Issue is listed.
  if (result.issuesError) found.notes = []
  return withIssues(
    {
      scope: { kind: 'repo', repo },
      ...numbers(rec(result.summary), queue.shared, queue.queued),
      notes: [
        ...(worker.answered === false && worker.error ? [`The queue was not read: ${errorWords(worker.error)}`] : []),
        ...(result.lastJobError ? [`The last Job could not be read: ${errorWords(result.lastJobError)}`] : []),
      ],
    },
    found,
    result,
  )
}

function hostsCard(result: Rec, args: Rec): CardData {
  const owner = text(result.owner) ?? text(args.org)
  const queue = rec(result.queue)
  const jobs = Array.isArray(result.jobs) ? runningFirst(result.jobs as WorkerJob[]) : undefined
  const errors: [unknown, string][] = [
    [result.statusError, 'The stations could not be read'],
    [result.queueError, 'The queue was not read'],
    [result.jobsError, 'Some jobs were not read'],
  ]
  const notes = errors.filter(([e]) => e).map(([e, what]) => `${what}: ${errorWords(e)}`)
  if (!jobs && notes.length === 0) notes.push('The running and queued jobs were not read.')
  return {
    scope: { kind: 'hosts', ...(owner ? { owner } : {}) },
    ...numbers({}, queue.shared, queue.queued),
    issues: [],
    needs: [],
    complete: true,
    ...(jobs ? { jobs } : {}),
    notes,
  }
}

// cardData maps the result of tool, called with args.
export function cardData(tool: CardTool, result: Rec, args: Rec): CardData {
  if (tool === 'view_repo') return repoCard(result, args)
  if (tool === 'view_hosts') return hostsCard(result, args)
  if (tool === 'view_delivered') return { scope: { kind: 'delivered' }, issues: [], needs: [], ...deliveredCard(result, args) }
  return personCard(result)
}
