// The Worker's stored state: per probe its ETags, last parsed result, due
// time and last error, and the LiveData last built from them. It is plain
// JSON, kept under one Durable Object storage key.

import type { ApiError, Blocker, LiveData, LiveRunners, Run, TrendDay } from './messages'

export const repos = ['taco3064/nibfin-core', 'taco3064/gh-nibfin', 'taco3064/nibfin-e2e', 'taco3064/nibfin-plugin'] as const

export const workflows = ['nibfin-issue.yml', 'nibfin-shared-runner.yml'] as const
export type Workflow = (typeof workflows)[number]

export const since = '2026-11-21T00:00:00+08:00'

// The Summary queries, each over every repository of repos. delivered has no
// created: qualifier: an Issue created before the date and closed with
// delivered after it counts.
const repoQualifiers = repos.map((r) => `repo:${r}`).join(' ')
export const createdQuery = `${repoQualifiers} is:issue created:>=${since}`
export const deliveredQuery = `${repoQualifiers} is:issue is:closed label:delivered closed:>=${since}`

// The shared Nibfin App and the Nibfin Plus App, whose failure requests the
// self-found failure count reads (Proposal R9.73). They are the GitHub App
// slugs of the verification line (nibfin-core) and of Plus (nibfin-plugin),
// set as the Worker's vars.
export interface Apps {
  nibfin: string
  plus: string
}

const appSlug = /^[a-z0-9][a-z0-9-]{0,63}$/

// readApps reads the two slugs; null when one is missing or is not a slug,
// so a mistyped value never adds qualifiers to a search.
export function readApps(nibfin: string | undefined, plus: string | undefined): Apps | null {
  return nibfin && plus && appSlug.test(nibfin) && appSlug.test(plus) ? { nibfin, plus } : null
}

// The totals of the closed failure requests of the per-user App the
// verification line used before the shared one, with the same qualifiers and
// exclusions as the live counts (none of them matched an exclusion), read on
// 2026-12-12. They are fixed history, added to the live counts.
export const formerAppTotals = { completed: 8, notPlanned: 5 } as const

// Titles of the requests Plus opens that are not failure reports, so they
// are taken off the failure and duplicate counts (Proposal R9.73). The
// sources: the "Spec updated" request, with legacy title "Proposal
// updated", of Plus's former Specification sync (removed from nibfin-plugin on
// 2026-12-23; its closed requests are still in the counts' range, so they stay
// excluded, R9.73); the Sentry request prefixed "Website error: " (src/sentry/body.ts
// TITLE_PREFIX; R13.6); the alert requests "CodeQL alerts" and "Dependency
// vulnerabilities" (src/alerts/text.ts ALERT_TEXTS; R13.14, R13.15). The
// titles "Dependency updates" (R13.19), "Language security updates" (R13.24)
// and "Language security updates: owner action" (R13.26) come from the
// Proposal text only: Plus does not open those requests yet. The language
// version upgrade requests are titled "Language version upgrade: <language>
// <target>" (nibfin-plugin src/upgrades/text.ts upgradeText; R13.30). Every other
// request of these two Apps is a failure report; the Nibfin App's requests
// are all "Verification failed: ...". The title sets must stay disjoint.
export const specTitles = ['Spec updated', 'Proposal updated']
export const websiteErrorPrefix = 'Website error: '
export const codeqlTitles = ['CodeQL alerts']
export const dependencyTitles = ['Dependency vulnerabilities', 'Dependency updates']
export const languageUpgradePrefix = 'Language version upgrade: '
export const languageTitles = ['Language security updates', 'Language security updates: owner action']

// failureTotalQuery counts every closed request of those two Apps with one
// close reason: completed for a failure, not-planned for a duplicate report.
export function failureTotalQuery(apps: Apps, reason: 'completed' | 'not-planned'): string {
  return `${repoQualifiers} is:issue author:app/${apps.nibfin} author:app/${apps.plus} label:request is:closed reason:${reason} closed:>=${since}`
}

// The candidates for the counts' exclusions: Plus's closed requests whose
// title has the word. The title search only narrows the list; the poller
// excludes a request by its exact title.
const plusClosedRequests = (apps: Apps) => `${repoQualifiers} is:issue author:app/${apps.plus} label:request is:closed closed:>=${since}`
export const specCandidatesQuery = (apps: Apps) => `${plusClosedRequests(apps)} updated in:title`
export const websiteCandidatesQuery = (apps: Apps) => `${plusClosedRequests(apps)} "Website error" in:title`
export const codeqlCandidatesQuery = (apps: Apps) => `${plusClosedRequests(apps)} CodeQL in:title`
export const dependencyCandidatesQuery = (apps: Apps) => `${plusClosedRequests(apps)} Dependency in:title`
export const languageCandidatesQuery = (apps: Apps) => `${plusClosedRequests(apps)} Language in:title`

// stuckQuery counts the Issues open now with pending, so it has no date.
export const stuckQuery = `${repoQualifiers} is:issue is:open label:pending`

// trendDays is the length of the delivered trend, today included.
export const trendDays = 7

// trendDayQuery is deliveredQuery closed on one Asia/Taipei date
// (YYYY-MM-DD), from its midnight to its last second. Today uses the same
// whole-day range, so the query for a date never changes as days pass.
export function trendDayQuery(date: string): string {
  return `${repoQualifiers} is:issue is:closed label:delivered closed:${date}T00:00:00+08:00..${date}T23:59:59+08:00`
}

const taipeiOffset = 8 * 3600_000 // Asia/Taipei is UTC+8, without daylight saving time

// taipeiDate is the Asia/Taipei date of an instant as YYYY-MM-DD, or "" for
// an invalid time.
export function taipeiDate(ms: number): string {
  if (!Number.isFinite(ms)) return ''
  return new Date(ms + taipeiOffset).toISOString().slice(0, 10)
}

// addDays moves a YYYY-MM-DD date by n days.
export function addDays(date: string, n: number): string {
  return new Date(Date.parse(`${date}T00:00:00Z`) + n * 86_400_000).toISOString().slice(0, 10)
}

// trendStart is the first day of the trend that ends today in Asia/Taipei.
export function trendStart(now: number): string {
  return addDays(taipeiDate(now), -(trendDays - 1))
}

// Source is anything a check reads: its last error and when it happened.
export interface Source {
  lastError: ApiError | null
  errorAt: number | null
}

// Probe is a conditional read. etags holds one ETag per page, or for the
// trend one per day in the order of its days.
export interface Probe<T> extends Source {
  etags: (string | null)[]
  result: T | null
  due: number // epoch ms
}

export interface IssueBase {
  number: number
  title: string
  url: string
  labels: string[]
  createdAt: string
}

export interface IssuesResult {
  pages: { issues: IssueBase[]; full: boolean }[]
}

export interface RunsResult {
  missing: boolean // the workflow does not exist in the repository
  runs: Run[]
  full: boolean // the page held 100 runs, so older runs were not read
}

// TrendResult holds the delivered count of each of the trendDays Taipei
// dates from start, oldest first, each read as one search total.
export interface TrendResult {
  start: string
  days: TrendDay[]
}

// SelfFoundPart is one stored search answer of the self-found read, kept
// under its request path with its ETag so a 304 keeps it. A total query
// answer sets total; a candidate page sets completed and notPlanned, the
// requests on it to exclude by close reason, and full, whether it held 100.
export interface SelfFoundPart {
  etag: string | null
  total: number
  completed: number
  notPlanned: number
  full: boolean
}

// SelfFoundResult holds the failure count (completed requests less the
// excluded ones), the duplicate count (not-planned less the excluded ones)
// and the parts they came from, all of one read.
export interface SelfFoundResult {
  failures: number
  duplicates: number
  parts: Record<string, SelfFoundPart>
}

export interface BlockersEntry {
  blockedBy: Blocker[]
  error?: ApiError
}

export interface RepoState {
  issues: Probe<IssuesResult>
  runs: Record<Workflow, Probe<RunsResult>>
}

// OwnerRead is the last read of the Owner's Worker GET /live: the counts
// and any job details, without an error, null before the first good read.
// A failed read keeps the last good result with its error. It is not one of
// the GitHub sources: its failure shows on the Runner capacity, not as a
// GitHub error.
export type OwnerRead = Source & { result: Omit<LiveRunners, 'error'> | null }

export interface State {
  version: 1
  repos: Record<string, RepoState>
  search: { created: Probe<{ total: number }>; delivered: Probe<{ total: number }>; trend: Probe<TrendResult>; selfFound: Probe<SelfFoundResult>; stuck: Probe<{ total: number }> }
  blockers: Source & { byIssue: Record<string, BlockersEntry> }
  owner: OwnerRead
  fatal: ApiError | null // a failure no probe could start past, the missing token
  okAt: number | null // the last check every source passed
  data: LiveData | null
  at: number | null // when data last changed
  seq: number // increments with each new data
  sentSeq: number // the seq last broadcast
}

function probe<T>(): Probe<T> {
  return { etags: [], result: null, due: 0, lastError: null, errorAt: null }
}

function freshRepo(): RepoState {
  return {
    issues: probe(),
    runs: { 'nibfin-issue.yml': probe(), 'nibfin-shared-runner.yml': probe() },
  }
}

export function initialState(): State {
  const r: Record<string, RepoState> = {}
  for (const repo of repos) r[repo] = freshRepo()
  return {
    version: 1,
    repos: r,
    search: { created: probe(), delivered: probe(), trend: probe(), selfFound: probe(), stuck: probe() },
    blockers: { byIssue: {}, lastError: null, errorAt: null },
    owner: { result: null, lastError: null, errorAt: null },
    fatal: null,
    okAt: null,
    data: null,
    at: null,
    seq: 0,
    sentSeq: 0,
  }
}

// loadedState fills in what a state stored by an older Worker lacks, so a
// Worker deployed over old storage reads it: the trend probe, added later,
// and a trend stored as close times rather than day counts, which is
// simply read again; the Owner's Worker read, which replaced the GitHub
// runner and job probes, whose stored answers are dropped; the self-found
// failure and stuck probes, added after them; and the entry of
// a repository added to repos later, which starts empty.
export function loadedState(state: State): State {
  const trend = state.search.trend as Probe<Partial<TrendResult>> | undefined
  if (!trend || (trend.result !== null && !Array.isArray(trend.result.days))) state.search.trend = probe()
  state.search.selfFound ??= probe()
  state.search.stuck ??= probe()
  state.owner ??= { result: null, lastError: null, errorAt: null }
  for (const repo of repos) state.repos[repo] ??= freshRepo()
  for (const repo of repos) {
    const r = state.repos[repo] as RepoState & Partial<Record<'runners' | 'inProgress' | 'jobs', unknown>>
    delete r.runners
    delete r.inProgress
    delete r.jobs
  }
  return state
}

// sources lists every source of the state in a fixed order.
export function sources(state: State): Source[] {
  const out: Source[] = []
  for (const repo of repos) {
    const r = state.repos[repo]
    out.push(r.issues, ...workflows.map((wf) => r.runs[wf]))
  }
  out.push(state.search.created, state.search.delivered, state.blockers, state.search.trend, state.search.selfFound, state.search.stuck)
  return out
}

// currentErrors returns the state's errors, the newest first.
export function currentErrors(state: State): ApiError[] {
  if (state.fatal) return [state.fatal]
  return sources(state)
    .filter((s) => s.lastError !== null)
    .sort((a, b) => (b.errorAt ?? 0) - (a.errorAt ?? 0))
    .map((s) => s.lastError as ApiError)
}
