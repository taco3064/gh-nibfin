// One check: the due conditional reads of every probe, the follow-up reads
// after a 200, the read of the Owner's Worker and the rebuilt LiveData.
// It is a function over the plain State, a GitHub client and the Owner's
// Worker reader, so tests drive it with fake answers.

import { buildLiveData, issueKey } from './build'
import { GitHubError, noToken, searchPath, type GitHub } from './github'
import type { OwnerReader } from './owner'
import type { ApiError, Blocker, Run, TrendDay } from './messages'
import {
  createdQuery,
  currentErrors,
  deliveredQuery,
  addDays,
  failureTotalQuery,
  formerAppTotals,
  repos,
  codeqlCandidatesQuery,
  codeqlTitles,
  dependencyCandidatesQuery,
  dependencyTitles,
  languageCandidatesQuery,
  languageTitles,
  languageUpgradePrefix,
  specCandidatesQuery,
  specTitles,
  stuckQuery,
  websiteCandidatesQuery,
  websiteErrorPrefix,
  trendDayQuery,
  trendDays,
  trendStart,
  workflows,
  type Apps,
  type BlockersEntry,
  type IssueBase,
  type IssuesResult,
  type Probe,
  type RunsResult,
  type SelfFoundPart,
  type SelfFoundResult,
  type Source,
  type State,
  type TrendResult,
} from './state'

export const minInterval = 30_000
// missingWorkflowInterval is how long a repository without a Nibfin
// workflow waits before that workflow is probed again.
export const missingWorkflowInterval = 600_000
const perPage = 100
const issuesPerQuery = 50

export interface CheckResult {
  state: State
  changed: boolean
  errors: ApiError[]
}

function asError(e: unknown): GitHubError {
  if (e instanceof GitHubError) return e
  return new GitHubError(0, null, { code: 'github_api_failed', message: `the check failed: ${e instanceof Error ? e.message : String(e)}` })
}

function fail(s: Source, e: GitHubError, now: number): void {
  s.lastError = e.apiError
  s.errorAt = now
}

function failProbe(p: Probe<unknown>, e: GitHubError, now: number): void {
  fail(p, e, now)
  p.due = e.retryAfter !== null ? now + e.retryAfter * 1000 : 0
}

function nextDue(now: number, pollInterval: number | null, interval: number): number {
  return now + Math.max(interval, (pollInterval ?? 0) * 1000)
}

function pass(s: Source): void {
  s.lastError = null
  s.errorAt = null
}

// Outcome is one probe's read: unchanged, new (to commit) or failed.
type Outcome<T> = { kind: 'skip' } | { kind: 'same'; poll: number | null } | { kind: 'new'; result: T; etags: (string | null)[]; poll: number | null } | { kind: 'failed'; error: GitHubError }

function commit<T>(p: Probe<T>, o: Outcome<T>, now: number, interval = minInterval): void {
  switch (o.kind) {
    case 'skip':
      return
    case 'same':
      pass(p)
      p.due = nextDue(now, o.poll, interval)
      return
    case 'new':
      pass(p)
      p.result = o.result
      p.etags = o.etags
      p.due = nextDue(now, o.poll, interval)
      return
    case 'failed':
      failProbe(p, o.error, now)
  }
}

// defer leaves a probe whose follow-up failed as it was, due again at the
// next check, so the next check reads the change again.
function defer(p: Probe<unknown>): void {
  p.due = 0
}

async function single<T>(gh: GitHub, p: Probe<T>, path: string, now: number, parse: (body: unknown) => T): Promise<Outcome<T>> {
  if (now < p.due) return { kind: 'skip' }
  try {
    const etag = p.result === null ? null : (p.etags[0] ?? null)
    const res = await gh.get(path, etag)
    if (res.status === 304 && p.result !== null) return { kind: 'same', poll: res.pollInterval }
    if (res.status === 304) throw new GitHubError(304, null, { code: 'github_api_failed', message: `GET ${path}: HTTP 304 without a stored answer` })
    return { kind: 'new', result: parse(res.body), etags: [res.etag], poll: res.pollInterval }
  } catch (e) {
    return { kind: 'failed', error: asError(e) }
  }
}

function obj(v: unknown): Record<string, unknown> {
  return v !== null && typeof v === 'object' ? (v as Record<string, unknown>) : {}
}

function list(v: unknown): unknown[] {
  return Array.isArray(v) ? v : []
}

function str(v: unknown): string {
  return typeof v === 'string' ? v : ''
}

function toIssueBase(item: Record<string, unknown>): IssueBase {
  return {
    number: Number(item.number),
    title: str(item.title),
    url: str(item.html_url),
    labels: list(item.labels).map((l) => (typeof l === 'string' ? l : str(obj(l).name))),
    createdAt: str(item.created_at),
  }
}

// readIssues reads every page of the open Issues up to the first short
// page, each with its own ETag. PRs are skipped, as status does.
async function readIssues(gh: GitHub, repo: string, p: Probe<IssuesResult>, now: number): Promise<Outcome<IssuesResult>> {
  if (now < p.due) return { kind: 'skip' }
  const pages: IssuesResult['pages'] = []
  const etags: (string | null)[] = []
  let changed = false
  let poll: number | null = null
  try {
    for (let page = 1; ; page++) {
      const path = `repos/${repo}/issues?state=open&per_page=${perPage}&page=${page}`
      const old = p.result?.pages[page - 1]
      const res = await gh.get(path, old ? (p.etags[page - 1] ?? null) : null)
      poll = Math.max(poll ?? 0, res.pollInterval ?? 0) || null
      let cur: IssuesResult['pages'][number]
      if (res.status === 304) {
        if (!old) throw new GitHubError(304, null, { code: 'github_api_failed', message: `GET ${path}: HTTP 304 without a stored answer` })
        cur = old
        etags.push(p.etags[page - 1] ?? null)
      } else {
        const items = list(res.body)
        cur = { issues: items.map(obj).filter((it) => !('pull_request' in it)).map(toIssueBase), full: items.length >= perPage }
        etags.push(res.etag)
        changed = true
      }
      pages.push(cur)
      if (!cur.full) break
    }
  } catch (e) {
    return { kind: 'failed', error: asError(e) }
  }
  if (pages.length !== (p.result?.pages.length ?? -1)) changed = true
  return changed ? { kind: 'new', result: { pages }, etags, poll } : { kind: 'same', poll }
}

function trendFail(what: string): GitHubError {
  return new GitHubError(200, null, { code: 'github_api_failed', message: `read the delivered trend: ${what}` })
}

// readTrend reads the delivered count of each of the trendDays Taipei dates
// that end today, oldest first, as one count-only search per date, so its
// cost does not grow with the number of Issues. A date the stored result
// already holds is asked for with its ETag and keeps its count on 304, also
// after the Taipei day has moved on. It fails as a whole, keeping the
// stored result and ETags, when a request fails or a search has no
// total_count or reports incomplete results. It is read when due, and at
// once when the Taipei day has moved past the stored one.
async function readTrend(gh: GitHub, p: Probe<TrendResult>, now: number): Promise<Outcome<TrendResult>> {
  const start = trendStart(now)
  const sameDay = p.result !== null && p.result.start === start
  if (now < p.due && (p.result === null || sameDay)) return { kind: 'skip' }
  const stored = new Map<string, { delivered: number; etag: string | null }>()
  p.result?.days.forEach((d, i) => stored.set(d.date, { delivered: d.delivered, etag: p.etags[i] ?? null }))
  const days: TrendDay[] = []
  const etags: (string | null)[] = []
  let changed = !sameDay
  let poll: number | null = null
  try {
    for (let i = 0; i < trendDays; i++) {
      const date = addDays(start, i)
      const path = searchPath(trendDayQuery(date))
      const old = stored.get(date)
      const etag = old?.etag ?? null
      const res = await gh.get(path, etag)
      poll = Math.max(poll ?? 0, res.pollInterval ?? 0) || null
      if (res.status === 304) {
        if (!old || etag === null) throw new GitHubError(304, null, { code: 'github_api_failed', message: `GET ${path}: HTTP 304 without a stored answer` })
        days.push({ date, delivered: old.delivered })
        etags.push(etag)
        continue
      }
      const body = obj(res.body)
      const total = body.total_count
      if (typeof total !== 'number') throw trendFail(`no total_count for ${date}`)
      if (body.incomplete_results === true) throw trendFail(`GitHub reported incomplete results for ${date}`)
      days.push({ date, delivered: total })
      etags.push(res.etag)
      changed = true
    }
  } catch (e) {
    return { kind: 'failed', error: asError(e) }
  }
  return changed ? { kind: 'new', result: { start, days }, etags, poll } : { kind: 'same', poll }
}

// slowInterval is the least time between reads of the self-found and stuck
// searches (Proposal R9.44 allows 30 to 60 s): with the trend they keep the
// search requests (about 26 a minute) under GitHub's 30.
export const slowInterval = 60_000
// searchPages is how many pages of 100 a search can return; GitHub answers
// no more than the first 1000 results.
const searchPages = 10

function selfFoundFail(what: string): GitHubError {
  return new GitHubError(200, null, { code: 'github_api_failed', message: `read the self-found failures: ${what}` })
}

// readSelfFound reads the failure and duplicate counts: the closed requests
// of the two Apps by close reason, less Plus's requests that are not failure
// reports (former spec updates, Website errors, CodeQL alerts, dependency and
// language security and language version upgrade requests), which are found by their exact titles among
// the candidates the title searches list, plus the fixed totals of the former per-user App.
// The stored parts keep GitHub's own answers, without those totals. Every
// page of each list is read up to the first short page. Each answer is asked for with its ETag and keeps its stored
// part on 304. It fails as a whole, keeping the stored result, when a
// request fails or a search has no total_count or reports incomplete
// results, so a count never mixes parts of different reads.
async function readSelfFound(gh: GitHub, p: Probe<SelfFoundResult>, now: number, apps: Apps | null): Promise<Outcome<SelfFoundResult>> {
  if (now < p.due) return { kind: 'skip' }
  if (!apps) return { kind: 'failed', error: selfFoundFail('the App names are not configured') }
  const old = p.result?.parts ?? {}
  const parts: Record<string, SelfFoundPart> = {}
  let poll: number | null = null
  let changed = p.result === null
  const part = async (path: string, parse: (items: Record<string, unknown>[]) => Omit<SelfFoundPart, 'etag' | 'total'>): Promise<SelfFoundPart> => {
    const prev = old[path]
    const res = await gh.get(path, prev?.etag ?? null)
    poll = Math.max(poll ?? 0, res.pollInterval ?? 0) || null
    if (res.status === 304) {
      if (!prev || prev.etag === null) throw new GitHubError(304, null, { code: 'github_api_failed', message: `GET ${path}: HTTP 304 without a stored answer` })
      return (parts[path] = prev)
    }
    const body = obj(res.body)
    if (typeof body.total_count !== 'number') throw selfFoundFail('a search has no total_count')
    if (body.incomplete_results === true) throw selfFoundFail('GitHub reported incomplete results')
    changed = true
    return (parts[path] = { etag: res.etag, total: body.total_count, ...parse(list(body.items).map(obj)) })
  }
  try {
    const total = (reason: 'completed' | 'not-planned') => part(searchPath(failureTotalQuery(apps, reason)), () => ({ completed: 0, notPlanned: 0, full: false }))
    const completed = await total('completed')
    const notPlanned = await total('not-planned')
    let excludedCompleted = 0
    let excludedNotPlanned = 0
    // Each list is matched only against its own titles, so an item two
    // searches return (a "Dependency updates" request is also in the
    // "updated" list) is never subtracted twice.
    const lists: [string, (title: string) => boolean][] = [
      [specCandidatesQuery(apps), (title) => specTitles.includes(title)],
      [websiteCandidatesQuery(apps), (title) => title.startsWith(websiteErrorPrefix)],
      [codeqlCandidatesQuery(apps), (title) => codeqlTitles.includes(title)],
      [dependencyCandidatesQuery(apps), (title) => dependencyTitles.includes(title)],
      [languageCandidatesQuery(apps), (title) => languageTitles.includes(title) || title.startsWith(languageUpgradePrefix)],
    ]
    for (const [q, mine] of lists) {
      for (let page = 1; ; page++) {
        const path = searchPath(q, { perPage, page })
        const pg = await part(path, (items) => {
          const out = { completed: 0, notPlanned: 0, full: items.length >= perPage }
          for (const it of items) {
            const title = str(it.title)
            if (str(obj(it.user).login) !== `${apps.plus}[bot]` || !mine(title)) continue
            if (it.state_reason === 'completed') out.completed++
            else if (it.state_reason === 'not_planned') out.notPlanned++
          }
          return out
        })
        excludedCompleted += pg.completed
        excludedNotPlanned += pg.notPlanned
        if (!pg.full) break
        if (page >= searchPages) throw selfFoundFail('a title search has more results than GitHub returns')
      }
    }
    const result = {
      failures: Math.max(0, completed.total - excludedCompleted) + formerAppTotals.completed,
      duplicates: Math.max(0, notPlanned.total - excludedNotPlanned) + formerAppTotals.notPlanned,
      parts,
    }
    return changed ? { kind: 'new', result, etags: [], poll } : { kind: 'same', poll }
  } catch (e) {
    return { kind: 'failed', error: asError(e) }
  }
}

// totalOf parses a count-only search answer of the query q.
function totalOf(q: string) {
  return (body: unknown): { total: number } => {
    const total = obj(body).total_count
    if (typeof total !== 'number') throw new GitHubError(200, null, { code: 'github_api_failed', message: `search ${q}: no total_count` })
    return { total }
  }
}

function parseRuns(repo: string) {
  return (body: unknown): RunsResult => {
    const items = list(obj(body).workflow_runs).map(obj)
    const runs: Run[] = items.map((j) => ({
      repo,
      name: str(j.display_title),
      workflow: str(j.name),
      status: str(j.status),
      conclusion: typeof j.conclusion === 'string' ? j.conclusion : null,
      createdAt: str(j.created_at),
      url: str(j.html_url),
    }))
    return { missing: false, runs, full: items.length >= perPage }
  }
}

const blockedFields = 'pageInfo { hasNextPage endCursor } nodes { number title state url repository { nameWithOwner } }'

interface BlockedConn {
  pageInfo?: { hasNextPage?: boolean; endCursor?: string }
  nodes?: ({ number: number; title: string; state: string; url: string; repository?: { nameWithOwner?: string } } | null)[]
}

function addBlockers(entry: BlockersEntry, conn: BlockedConn): void {
  for (const n of conn.nodes ?? []) {
    if (n) entry.blockedBy.push({ repo: n.repository?.nameWithOwner ?? '', number: n.number, title: n.title, state: n.state, url: n.url } satisfies Blocker)
  }
}

function gqlFail(what: string, message: string): ApiError {
  return { code: 'github_api_failed', message: `${what}: ${message}` }
}

interface Part {
  repo: string
  issues: number[]
}

// readBlockers reads the blockers of the listed Issues in queries of at
// most 50 Issues, then the pages past the first 100 blockers of an Issue.
// It ports internal/status/graph.go. A failed request throws; an error
// path naming one Issue sets only that Issue's error.
export async function readBlockers(gh: GitHub, listed: { repo: string; issues: number[] }[]): Promise<Record<string, BlockersEntry>> {
  const out: Record<string, BlockersEntry> = {}
  const queries: Part[][] = []
  let cur: Part[] = []
  let n = 0
  for (const g of listed) {
    for (let rest = g.issues; rest.length > 0;) {
      if (n === issuesPerQuery) {
        queries.push(cur)
        cur = []
        n = 0
      }
      const k = Math.min(issuesPerQuery - n, rest.length)
      cur.push({ repo: g.repo, issues: rest.slice(0, k) })
      rest = rest.slice(k)
      n += k
    }
  }
  if (cur.length > 0) queries.push(cur)

  const cursors = new Map<string, string>()
  for (const parts of queries) {
    const decl: string[] = []
    const body: string[] = []
    const vars: Record<string, unknown> = {}
    parts.forEach((p, k) => {
      const [owner, name] = p.repo.split('/')
      decl.push(`$r${k}o: String!`, `$r${k}n: String!`)
      vars[`r${k}o`] = owner
      vars[`r${k}n`] = name
      body.push(`r${k}: repository(owner: $r${k}o, name: $r${k}n) {${p.issues.map((num, j) => ` i${j}: issue(number: ${num}) { blockedBy(first: 100) { ${blockedFields} } }`).join('')} }`)
      for (const num of p.issues) out[issueKey(p.repo, num)] = { blockedBy: [] }
    })
    const query = `query(${decl.join(', ')}) { ${body.join(' ')} }`
    const ans = await gh.graphql(query, vars)
    const setErr = (repo: string, num: number, e: ApiError) => {
      const entry = out[issueKey(repo, num)]
      entry.error ??= e
    }
    const names = parts.map((p) => p.repo).join(', ')
    for (const item of ans.errors) {
      const [a, b] = item.path.map(String)
      const k = a?.startsWith('r') ? Number(a.slice(1)) : NaN
      const p = Number.isInteger(k) ? parts[k] : undefined
      if (!p) {
        for (const q of parts) for (const num of q.issues) setErr(q.repo, num, gqlFail(`read the blockers of ${names}`, item.message))
        continue
      }
      const j = b?.startsWith('i') ? Number(b.slice(1)) : NaN
      if (Number.isInteger(j) && j < p.issues.length) {
        setErr(p.repo, p.issues[j], gqlFail(`read the blockers of ${p.repo}#${p.issues[j]}`, item.message))
        continue
      }
      for (const num of p.issues) setErr(p.repo, num, gqlFail(`read ${p.repo}`, item.message))
    }
    parts.forEach((p, k) => {
      const repoData = ans.data?.[`r${k}`] as Record<string, { blockedBy?: BlockedConn } | null> | null | undefined
      p.issues.forEach((num, j) => {
        const entry = out[issueKey(p.repo, num)]
        if (entry.error) return
        const node = repoData?.[`i${j}`]
        if (!repoData || !node?.blockedBy) {
          entry.error = gqlFail(repoData ? `read the blockers of ${p.repo}#${num}` : `read ${p.repo}`, 'not returned')
          return
        }
        addBlockers(entry, node.blockedBy)
        if (node.blockedBy.pageInfo?.hasNextPage && node.blockedBy.pageInfo.endCursor) cursors.set(issueKey(p.repo, num), node.blockedBy.pageInfo.endCursor)
      })
    })
  }

  for (const g of listed) {
    for (const num of g.issues) {
      const entry = out[issueKey(g.repo, num)]
      let cursor = cursors.get(issueKey(g.repo, num)) ?? ''
      const [owner, name] = g.repo.split('/')
      const what = `read the blockers of ${g.repo}#${num}`
      while (cursor !== '' && !entry.error) {
        const query = `query($o: String!, $n: String!, $c: String!) { repository(owner: $o, name: $n) { issue(number: ${num}) { blockedBy(first: 100, after: $c) { ${blockedFields} } } } }`
        const after = cursor
        cursor = ''
        try {
          const ans = await gh.graphql(query, { o: owner, n: name, c: after })
          const conn = (ans.data?.repository as { issue?: { blockedBy?: BlockedConn } | null } | null | undefined)?.issue?.blockedBy
          if (ans.errors.length > 0) entry.error = gqlFail(what, ans.errors[0].message)
          else if (!conn) entry.error = gqlFail(what, 'not returned')
          else {
            addBlockers(entry, conn)
            if (conn.pageInfo?.hasNextPage && conn.pageInfo.endCursor) cursor = conn.pageInfo.endCursor
          }
        } catch (e) {
          entry.error = asError(e).apiError
        }
      }
    }
  }
  return out
}

// readOwner reads the Owner's Worker into state.owner: a failed read keeps
// the last good counts and any job details with its error.
async function readOwner(state: State, owner: OwnerReader, now: number): Promise<void> {
  const a = await owner()
  if (a.ok) {
    state.owner.result = a.runners
    pass(state.owner)
  } else {
    state.owner.lastError = a.error
    state.owner.errorAt = now
  }
}

// check runs one check at now. It returns the new state (the input is not
// changed), whether the built LiveData changed, and the current GitHub
// errors. The Owner's Worker is read on every check, also without a
// GitHub token; its error shows on the Runner capacity.
export async function check(input: State, gh: GitHub, now: number, owner: OwnerReader, apps: Apps | null): Promise<CheckResult> {
  const state = structuredClone(input)
  await readOwner(state, owner, now)
  if (!gh.hasToken) {
    state.fatal = noToken
    return { state, ...rebuilt(state, now), errors: currentErrors(state) }
  }
  state.fatal = null

  const issueOutcomes: Record<string, Outcome<IssuesResult>> = {}
  for (const repo of repos) {
    const r = state.repos[repo]
    issueOutcomes[repo] = await readIssues(gh, repo, r.issues, now)
    const io = issueOutcomes[repo]
    if (io.kind === 'failed') {
      commit(r.issues, io, now)
      if (io.error.notFound) {
        r.issues.result = null
        r.issues.etags = []
      }
    }

    for (const wf of workflows) {
      const p = r.runs[wf]
      const o = await single(gh, p, `repos/${repo}/actions/workflows/${wf}/runs?per_page=${perPage}`, now, parseRuns(repo))
      if (o.kind === 'failed' && o.error.notFound) {
        pass(p)
        p.result = { missing: true, runs: [], full: false }
        p.etags = []
        p.due = now + missingWorkflowInterval
      } else {
        commit(p, o, now)
      }
    }
  }

  for (const [p, q] of [
    [state.search.created, createdQuery],
    [state.search.delivered, deliveredQuery],
  ] as const) {
    commit(p, await single(gh, p, searchPath(q), now, totalOf(q)), now)
  }

  // Blockers in another repository close there without changing this
  // repository's list, so any new list re-reads the blockers of all.
  const listed = repos.map((repo) => {
    const o = issueOutcomes[repo]
    const result = o.kind === 'new' ? o.result : state.repos[repo].issues.result
    return { repo, issues: (result?.pages ?? []).flatMap((pg) => pg.issues.map((i) => i.number)) }
  })
  const anyNew = repos.some((repo) => issueOutcomes[repo].kind === 'new')
  const retry = listed.some((g) => g.issues.some((num) => state.blockers.byIssue[issueKey(g.repo, num)]?.error !== undefined || !state.blockers.byIssue[issueKey(g.repo, num)]))
  // A failed blocker query is retried on the next check even when the
  // lists then answer 304, so its error clears.
  let blockersOk = true
  if (anyNew || retry || state.blockers.lastError !== null) {
    try {
      state.blockers.byIssue = await readBlockers(gh, listed)
      pass(state.blockers)
    } catch (e) {
      blockersOk = false
      fail(state.blockers, asError(e), now)
    }
  }
  for (const repo of repos) {
    const o = issueOutcomes[repo]
    if (o.kind === 'failed') continue
    if (o.kind === 'new' && !blockersOk) defer(state.repos[repo].issues)
    else commit(state.repos[repo].issues, o, now)
  }

  // The trend and the self-found and stuck counts run last: a spent request
  // budget then holds back only them, read again on the next check.
  commit(state.search.trend, await readTrend(gh, state.search.trend, now), now)
  commit(state.search.selfFound, await readSelfFound(gh, state.search.selfFound, now, apps), now, slowInterval)
  commit(state.search.stuck, await single(gh, state.search.stuck, searchPath(stuckQuery), now, totalOf(stuckQuery)), now, slowInterval)

  const errors = currentErrors(state)
  if (errors.length === 0) state.okAt = now
  return { state, ...rebuilt(state, now), errors }
}

// rebuilt builds the LiveData and stores it when it changed.
function rebuilt(state: State, now: number): { changed: boolean } {
  const data = buildLiveData(state)
  const changed = JSON.stringify(data) !== JSON.stringify(state.data)
  if (changed) {
    state.data = data
    state.at = now
    state.seq++
  }
  return { changed }
}
