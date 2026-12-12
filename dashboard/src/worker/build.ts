// Building the served LiveData from the stored check results. toIssue and the
// run order are TypeScript ports of the status rules in internal/status,
// which cannot run in a Worker.

import type { ApiError, Issue, LiveData, LiveRunners, RepoData, Run, RunnerJob, Summary } from './messages'
import type { BlockersEntry, IssueBase, RunsResult, State } from './state'
import { repos, since, workflows } from './state'

const runPrefix = 'nibfin · '

// issueOfTitle returns "owner/repo#n", lower case, from a run title
// "Nibfin · OWNER/REPO#N · …", or "" for any other title (the @ref route
// runs among them).
export function issueOfTitle(title: string): string {
  const t = title.toLowerCase()
  if (!t.startsWith(runPrefix)) return ''
  const rest = t.slice(runPrefix.length)
  const sep = rest.indexOf(' · ')
  if (sep < 0) return ''
  const head = rest.slice(0, sep)
  const hash = head.indexOf('#')
  if (hash < 0) return ''
  const repo = head.slice(0, hash)
  const num = head.slice(hash + 1)
  if (num === '' || /[@# ]/.test(repo)) return ''
  if (!/^[1-9][0-9]*$/.test(num)) return ''
  const slash = repo.indexOf('/')
  if (slash <= 0) return ''
  const name = repo.slice(slash + 1)
  if (name === '' || name.includes('/')) return ''
  return `${repo}#${num}`
}

// compareRuns orders runs newest first, then by URL, as status does.
function compareRuns(a: Run, b: Run): number {
  const ta = Date.parse(a.createdAt)
  const tb = Date.parse(b.createdAt)
  if (!Number.isNaN(ta) && !Number.isNaN(tb)) {
    if (ta !== tb) return tb - ta
  } else if (a.createdAt !== b.createdAt) {
    return a.createdAt > b.createdAt ? -1 : 1
  }
  return a.url < b.url ? -1 : a.url > b.url ? 1 : 0
}

export function issueKey(repo: string, number: number): string {
  return `${repo}#${number}`.toLowerCase()
}

function notRead(what: string): ApiError {
  return { code: 'github_api_failed', message: `${what}: not read yet` }
}

interface RunsView {
  byIssue: Map<string, Run[]>
  full: RunsResult[] // pages that held a full 100 runs
  error: ApiError | null
}

function runsView(state: State): RunsView {
  const byIssue = new Map<string, Run[]>()
  const full: RunsResult[] = []
  let error: ApiError | null = null
  for (const repo of repos) {
    for (const wf of workflows) {
      const p = state.repos[repo].runs[wf]
      if (p.result === null) {
        error ??= p.lastError ?? notRead(`the ${wf} runs of ${repo}`)
        continue
      }
      if (p.result.missing) continue
      if (p.result.full) full.push(p.result)
      for (const run of p.result.runs) {
        const key = issueOfTitle(run.name)
        if (key === '') continue
        const list = byIssue.get(key)
        if (list) list.push(run)
        else byIssue.set(key, [run])
      }
    }
  }
  return { byIssue, full, error }
}

function truncated(page: RunsResult, createdAt: string): boolean {
  const created = Date.parse(createdAt)
  let oldest = Infinity
  for (const run of page.runs) {
    const t = Date.parse(run.createdAt)
    if (!Number.isNaN(t)) oldest = Math.min(oldest, t)
  }
  return Number.isNaN(created) || oldest > created
}

function toIssue(repo: string, base: IssueBase, blockers: BlockersEntry | undefined, runs: RunsView): Issue {
  const key = issueKey(repo, base.number)
  const is: Issue = {
    number: base.number,
    title: base.title,
    url: base.url,
    labels: [...base.labels],
    pause: base.labels.some((l) => l.toLowerCase() === 'pause'),
    pending: base.labels.some((l) => l.toLowerCase() === 'pending'),
    createdAt: base.createdAt,
    blockedBy: blockers ? blockers.blockedBy.map((b) => ({ ...b })) : [],
    runs: [...(runs.byIssue.get(key) ?? [])].sort(compareRuns),
  }
  if (!blockers) is.blockedByError = notRead(`the blockers of ${repo}#${base.number}`)
  else if (blockers.error) is.blockedByError = blockers.error
  if (runs.error) is.runsError = runs.error
  if (runs.full.some((page) => truncated(page, base.createdAt))) is.runsTruncated = true
  return is
}

function repoData(state: State, repo: string, runs: RunsView): RepoData {
  const p = state.repos[repo].issues
  const out: RepoData = { repo: `github.com/${repo}`, issues: [] }
  if (p.result === null) {
    out.issuesError = p.lastError ?? notRead(`the open Issues of ${repo}`)
    return out
  }
  out.issues = p.result.pages.flatMap((page) => page.issues).map((base) => toIssue(repo, base, state.blockers.byIssue[issueKey(repo, base.number)], runs))
  return out
}

// liveRunners is the Runner capacity of the Owner's Worker as last read;
// before a good read every count is 0, there are no job details and the
// error says why.
function liveRunners(state: State): LiveRunners {
  const o = state.owner
  const out: LiveRunners = o.result ? { ...o.result, slots: o.result.slots.map((x) => ({ ...x })) } : { online: 0, total: 0, slots: [], queued: 0, running: 0 }
  if (o.result?.shared) out.shared = { ...o.result.shared }
  if (o.result?.jobs) out.jobs = o.result.jobs.map((x) => ({ ...x }))
  const error = o.lastError ?? (o.result ? null : notRead('the station capacity of the Nibfin Worker'))
  if (error) out.error = error
  return out
}

function summary(state: State): Summary {
  const { created, delivered, trend, selfFound, stuck } = state.search
  const out: Summary = {
    since,
    created: created.result?.total ?? null,
    delivered: delivered.result?.total ?? null,
    failures: selfFound.result?.failures ?? null,
    duplicates: selfFound.result?.duplicates ?? null,
    stuck: stuck.result?.total ?? null,
  }
  // The trend carries counts only, never the Issues it read.
  if (trend.result !== null && trend.lastError === null) out.days = trend.result.days
  let error = created.lastError ?? delivered.lastError
  if (!error && (out.created === null || out.delivered === null)) error = notRead('the Summary')
  error ??= trend.lastError ?? selfFound.lastError ?? stuck.lastError
  if (error) out.error = error
  return out
}

// publicJob picks the public fields of one job, so a host or Runner name
// held beside them is never sent.
function publicJob({ provider, repo, issue, title, stage }: RunnerJob): RunnerJob {
  return title === undefined ? { provider, repo, issue, stage } : { provider, repo, issue, title, stage }
}

// publicData keeps exactly the public fields of the Runner capacity
// (Proposal R9.11, R9.57). The hub sends each snapshot through it, so data
// stored before the Runners came from the Owner's Worker, which listed
// GitHub runners, is never sent: it becomes zero counts with an error.
export function publicData(data: LiveData): LiveData {
  const r = data.runners as LiveRunners | unknown[]
  if (Array.isArray(r) || r === null || typeof r !== 'object') {
    return { ...data, runners: { online: 0, total: 0, slots: [], queued: 0, running: 0, error: notRead('the station capacity of the Nibfin Worker') } }
  }
  const { online, total, slots, shared, queued, running, jobs, error } = r
  const out: LiveRunners = { online, total, slots: slots.map(({ provider, total: t, busy }) => ({ provider, total: t, busy })), queued, running }
  if (shared) out.shared = { total: shared.total, busy: shared.busy }
  if (Array.isArray(jobs)) out.jobs = jobs.map(publicJob)
  if (error) out.error = { code: error.code, message: error.message }
  return { ...data, runners: out }
}

export function buildLiveData(state: State): LiveData {
  const runs = runsView(state)
  return {
    repos: repos.map((repo) => repoData(state, repo, runs)),
    summary: summary(state),
    runners: liveRunners(state),
  }
}
