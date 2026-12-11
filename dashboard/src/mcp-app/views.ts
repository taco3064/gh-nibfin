// Maps the results of the Worker's view tools (view_person, view_repo,
// view_hosts) to the Dashboard's PersonView, RepoView and WorkerReport. A part
// the tools do not answer is left absent or null with its error, so the views
// show it as not read, never as data (Proposal R9.34). Nothing of this
// machine is included (Proposal R14.17): host and latestImage are empty
// placeholders that the views do not show for a source with localData false.

import type {
  ApiError,
  HostReport,
  IssueJob,
  NibfinReport,
  PersonView,
  RepoIssues,
  RepoView,
  StatusIssue,
  WorkerReport,
} from '@/lib/status'

export type Rec = Record<string, unknown>

export const rec = (v: unknown): Rec => (v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Rec) : {})
export const list = <T = Rec>(v: unknown): T[] => (Array.isArray(v) ? (v as T[]) : [])
export const text = (v: unknown): string | undefined => (typeof v === 'string' ? v : undefined)

export const reposNotRead: ApiError = {
  code: 'REPOS_NOT_READ',
  message: 'the Worker does not list the repositories that use Nibfin; enter OWNER/REPO',
}

const noHost: HostReport = { host: {}, memory: { totalKB: 0, availableKB: 0 }, providers: null }

// LiveJob is a running or waiting job of the Worker's queue (view tools'
// liveJobs).
interface LiveJob {
  repo: string
  issue?: number
  stage: string
  state: string
  host?: string
  waiting?: string
}

const sameRepo = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()

// withLive adds the running and waiting jobs of liveJobs to the Issues of
// repo, after the finished jobs the Issue already has. A live job has no
// start time of its own, so the time of the read orders it as the newest.
export function withLive(issues: StatusIssue[] | null, repo: string, live: readonly LiveJob[], at: string): StatusIssue[] | null {
  if (!issues) return issues
  return issues.map((is) => {
    const own = live.filter((j) => j.issue === is.number && sameRepo(j.repo, repo))
    if (own.length === 0) return is
    const jobs: IssueJob[] = own.map((j) =>
      j.state === 'running'
        ? { stage: j.stage, state: 'running', startedAt: at, ...(j.host ? { host: j.host } : {}) }
        : { stage: j.stage, state: 'held', code: j.waiting ?? 'queued', startedAt: at, ...(j.host ? { host: j.host } : {}) },
    )
    return { ...is, jobs: [...jobs, ...(is.jobs ?? [])] }
  })
}

// personView maps the result of view_person.
export function personView(result: Rec, at: string): PersonView {
  const live = list<LiveJob>(result.liveJobs)
  const repos = list<RepoIssues>(result.repos).map((r) => ({ ...r, issues: withLive(r.issues, r.repo, live, at) }))
  return {
    host: noHost,
    latestImage: {},
    githubHost: 'github.com',
    ...(text(result.user) ? { user: text(result.user) } : {}),
    repos,
    truncated: result.truncated === true,
    ...(result.issuesError ? { issuesError: result.issuesError as ApiError } : {}),
    nibfinRepos: null,
    nibfinReposError: reposNotRead,
  }
}

// repoView maps the result of view_repo. Its health is the Worker's own
// answer: whether it answered and its queue, or why it did not.
export function repoView(result: Rec, at: string): RepoView {
  const name = text(result.repo) ?? ''
  const live = list<LiveJob>(result.liveJobs)
  const health = rec(result.health)
  const worker = rec(health.worker)
  const nibfin: NibfinReport = {
    path: 'worker',
    host: 'absent',
    ...(worker.answered === false && worker.error ? { buildError: worker.error as ApiError } : {}),
    workers: [{ url: '', ...(worker.queue ? { queue: worker.queue as WorkerReport['queue'] } : {}), repos: null }],
  }
  return {
    nibfin,
    host: noHost,
    latestImage: {},
    repo: name.includes('/') && name.split('/').length === 2 ? `github.com/${name}` : name,
    issues: withLive(list<StatusIssue>(result.issues), name, live, at),
    ...(result.issuesError ? { issuesError: result.issuesError as ApiError } : {}),
    permission: typeof result.permission === 'string' ? result.permission : null,
    ...(result.lastJob ? { lastJob: result.lastJob as RepoView['lastJob'] } : {}),
    ...(result.lastJobError ? { lastJobError: result.lastJobError as ApiError } : {}),
    nibfinRepos: null,
    nibfinReposError: reposNotRead,
  }
}

// notRead is a WorkerReport for an installation whose report could not be read.
export function failedWorker(url: string, installation: number | undefined, owner: string | undefined, error: ApiError): WorkerReport {
  return {
    url,
    ...(installation !== undefined ? { installation } : {}),
    ...(owner ? { owner } : {}),
    statusError: error,
    repos: null,
  }
}

// nibfinOf is the Station view's report: the Workers read so far. A source
// that reads no host has no local station, which the views do not show.
export function nibfinOf(workers: WorkerReport[], error?: ApiError): NibfinReport {
  return { path: 'worker', source: 'host', host: 'absent', workers, ...(error ? { error } : {}) }
}
