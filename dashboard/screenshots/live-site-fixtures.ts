// Fictional live data for the site's Live page and Home summary (#365): the
// Worker's four repository names with made-up Issues, runs and runners.
// Fictional host and Runner names are listed for the checks: the page must
// never show one.

import type { LiveData, LiveEvent } from '../src/worker/messages'

export const liveUrl = 'wss://nibfin-live.tabacotaco.workers.dev/live'

const owner = 'taco3064'
const gh = 'https://github.com'
export const repoNames = ['nibfin-core', 'gh-nibfin', 'nibfin-e2e', 'nibfin-plugin'] as const
const full = (name: string) => `${owner}/${name}`

type Issue = LiveData['repos'][number]['issues'] extends (infer T)[] | null ? T : never
type Blocker = NonNullable<Issue['blockedBy']>[number]

const blocker = (repo: string, number: number, title: string, state: 'OPEN' | 'CLOSED' = 'OPEN'): Blocker => ({
  repo,
  number,
  title,
  state,
  url: `${gh}/${repo}/issues/${number}`,
})

const stages = [['scope'], ['scope', 'shaped'], ['scope', 'shaped', 'delivered'], []]

function issue(repo: string, number: number, title: string, blockedBy: Blocker[] | null, over: Partial<Issue> = {}): Issue {
  const labels = [...stages[number % 4]]
  const pause = number % 11 === 0
  if (pause) labels.push('pause')
  return {
    number,
    title,
    url: `${gh}/${repo}/issues/${number}`,
    labels,
    pause,
    pending: false,
    createdAt: '2026-11-22T09:00:00Z',
    blockedBy,
    runs:
      number % 3 === 0
        ? [
            {
              repo,
              name: `Nibfin · ${repo}#${number} · shape`,
              workflow: 'Nibfin shared runner',
              status: 'completed',
              conclusion: 'success',
              createdAt: '2026-11-23T10:00:00Z',
              url: `${gh}/${repo}/actions/runs/${9000 + number}`,
            },
          ]
        : [],
    ...over,
  }
}

// coreIssues is a graph of about 60 Issues: chains, a wide layer, cross
// repository and closed blockers, an unread blocker list and runs.
function coreIssues(): Issue[] {
  const r = full('nibfin-core')
  const own = (n: number, state: 'OPEN' | 'CLOSED' = 'OPEN') => blocker(r, n, `Core task ${n}`, state)
  const out: Issue[] = [issue(r, 1, 'Fictional foundation: shared stage runner', [])]
  for (let c = 0; c < 5; c++) {
    for (let i = 0; i < 5; i++) {
      const n = 10 + c * 5 + i
      const bs: Blocker[] = i > 0 ? [own(n - 1)] : c % 2 === 0 ? [own(1)] : [blocker(full('gh-nibfin'), 300 + c, `CLI prerequisite ${300 + c}`)]
      if (i === 2 && c % 2 === 0) bs.push(own(500 + c, 'CLOSED'))
      out.push(issue(r, n, `Chain ${c + 1} step ${i + 1}: ${['design', 'schema', 'stage', 'checks', 'rollout'][i]}`, bs))
    }
  }
  for (let n = 40; n < 60; n++) out.push(issue(r, n, `Wide layer task ${n}`, [own(1)]))
  out.push(issue(r, 60, 'Blockers of this Issue could not be read', null, { blockedByError: { code: 'github_error', message: 'blocked-by of #60: HTTP 502' } }))
  for (let n = 61; n <= 66; n++) out.push(issue(r, n, `Standalone improvement ${n}`, []))
  out.push(issue(r, 67, 'Older runs may be missing for this Issue', [], { runsTruncated: true }))
  return out
}

// The fictional delivered trend: 21 to 27 Nov, today last, one day without
// a delivery.
export const trendCounts = [4, 9, 0, 7, 12, 6, 3]
const trendDays = trendCounts.map((delivered, i) => ({ date: `2026-11-${21 + i}`, delivered }))

// withoutDays is data whose trend was never read or whose last read failed.
export function withoutDays(data: LiveData): LiveData {
  const { days: _days, ...summary } = data.summary
  return { ...data, summary }
}

// withoutPracticeCounts is the data of a Worker that does not send the
// failure, duplicate and stuck counts.
export function withoutPracticeCounts(data: LiveData): LiveData {
  const { failures: _f, duplicates: _d, stuck: _s, ...summary } = data.summary
  return { ...data, summary }
}

// runnerName is a fictional host or Runner name: the Live data never
// carries one, and the page must never show one.
const runnerName = (n: number) => `fictional-host-${n}-runner`

// jobs are the busy slots' work: a repository name without a break
// opportunity, a long title and a job without a title.
export const longRepo = `${owner}/anextremelylongfictionalrepositorynamewithoutanybreakopportunityatall`
export const longTitle =
  'Keep the whole of a very long Issue title readable on a narrow phone, including <b>markup</b> shown as text and averyveryveryveryveryveryveryveryveryveryverylongwordwithoutspaces'
const jobs: NonNullable<LiveData['runners']['jobs']> = [
  { provider: 'claude', repo: longRepo, issue: 12345, title: longTitle, stage: 'deliver' },
  { provider: 'claude', repo: full('gh-nibfin'), issue: 7, stage: 'scope' },
  { provider: 'codex', repo: full('nibfin-core'), issue: 23, title: 'Show the queue on the Live page', stage: 'shape' },
]

// withoutJobs is the data of a Worker that reports no job details.
export function withoutJobs(data: LiveData): LiveData {
  const runners = { ...data.runners }
  delete runners.jobs
  return { ...data, runners }
}

export function liveData(created = 128, delivered = 57, second = false): LiveData {
  const core = full('nibfin-core')
  const cli = full('gh-nibfin')
  return {
    repos: [
      { repo: `github.com/${core}`, issues: coreIssues() },
      { repo: `github.com/${cli}`, issues: null, issuesError: { code: 'github_api_failed', message: `GET repos/${cli}/issues: HTTP 502` } },
      { repo: `github.com/${full('nibfin-e2e')}`, issues: [] },
      { repo: `github.com/${full('nibfin-plugin')}`, issues: [] },
    ],
    summary: { since: '2026-11-21T00:00:00+08:00', created, delivered, failures: 5, duplicates: 2, stuck: 1, days: trendDays },
    // The Owner's Worker state: two of three hosts online, four concurrent jobs, and
    // the details of the busy ones. The per-provider form repeats the shared
    // total under each provider.
    runners: {
      online: 2,
      total: 3,
      slots: [
        { provider: 'claude', total: 4, busy: second ? 3 : 2 },
        { provider: 'codex', total: 4, busy: 1 },
      ],
      shared: { total: 4, busy: second ? 4 : 3 },
      queued: 5,
      running: second ? 4 : 3,
      jobs: second ? [...jobs, { provider: 'claude', repo: core, issue: 41, title: 'Retry a failed read', stage: 'review' }] : jobs,
    },
  }
}

export const runnerNames = [1, 2, 3, 4, 5].map(runnerName)

export const event = (e: LiveEvent) => JSON.stringify(e)

// withoutIssues drops nibfin-core's Issues numbered in gone, and the blocker
// entries that point at them, as a snapshot does once they are closed and
// leave the graph (#454).
export function withoutIssues(data: LiveData, gone: number[]): LiveData {
  const core = full('nibfin-core')
  const left = (b: Blocker) => b.repo !== core || !gone.includes(b.number)
  return {
    ...data,
    repos: data.repos.map((r) =>
      r.repo !== `github.com/${core}` || !r.issues
        ? r
        : { ...r, issues: r.issues.filter((i) => !gone.includes(i.number)).map((i) => (i.blockedBy ? { ...i, blockedBy: i.blockedBy.filter(left) } : i)) },
    ),
  }
}
