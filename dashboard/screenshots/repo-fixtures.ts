// Fictional repository-view status bodies for the repository view
// screenshots (#353). None of it names a real repository, account or run.
// They follow status.RepoView in schema/status.schema.json.

import { hosts, nibfinRepos, workerRepos } from './person-fixtures'
import { ago, gistSource, hostSource, nibfinHost, records, workerURL } from './worker-fixtures'

const gh = 'https://github.com'
const ghe = 'https://ghe.example.test'
const error = (code: string, message: string) => ({ code, message })

type Blocker = { repo: string; number: number; title: string; state: 'OPEN' | 'CLOSED'; url: string }

const blocker = (repo: string, number: number, title: string, state: 'OPEN' | 'CLOSED' = 'OPEN', base = gh): Blocker => ({
  repo,
  number,
  title,
  state,
  url: `${base}/${repo}/issues/${number}`,
})

const stageLabels = [['scope'], ['scope', 'shaped'], ['scope', 'shaped', 'delivered'], []]

// repairOf gives the pending Issues the repair states in turn (Proposal
// R9.52), and every fourth none: its repair state was not read.
function repairOf(number: number, record: string): Record<string, unknown> {
  switch ((number / 13) % 4) {
    case 1:
      return { repair: { state: 'repairing', reason: 'Shape review failed; the repair stage amends the Shape.', record } }
    case 2:
      return {
        repair: {
          state: 'choose',
          reason: 'The Issue asks for two storage backends; pick one.',
          category: 'Unclear requirement',
          record,
          options: [
            { number: 1, title: 'Keep object storage', consequence: 'Deliver goes on as shaped.', issueChange: 'none', recommended: true },
            { number: 2, title: 'Use the database', consequence: 'Shape runs again.', issueChange: 'adds a storage clause', recommended: false },
          ],
        },
      }
    case 3:
      return { repair: { state: 'act', reason: 'The Runner has no provider login.', category: 'Environment', record, advice: 'Log in on the runner host.' } }
    default:
      return {}
  }
}

function issue(repo: string, number: number, title: string, blockedBy: Blocker[] | undefined, over: Record<string, unknown> = {}, base = gh) {
  const labels = [...stageLabels[number % 4]]
  const pause = number % 11 === 0
  const pending = number % 13 === 0
  if (pause) labels.push('pause')
  if (pending) labels.push('pending')
  return {
    number,
    title,
    url: `${base}/${repo}/issues/${number}`,
    labels,
    pause,
    pending,
    ...(pending ? { pendingComment: `${base}/${repo}/issues/${number}#issuecomment-${7000 + number}` } : {}),
    ...(pending ? repairOf(number, `${base}/${repo}/issues/${number}#issuecomment-${8000 + number}`) : {}),
    createdAt: '2026-11-02T09:00:00Z',
    ...(blockedBy !== undefined ? { blockedBy } : {}),
    runs: [],
    jobs: [],
    ...over,
  }
}

const registration = { repo: 'acme/app', by: 'octo-dev', at: ago(10_000), worker: workerURL }

// repoView is a registered repository whose last job succeeded, on a host
// that runs the latest image.
function repoView(repo: string, over: Record<string, unknown>) {
  return {
    schemaVersion: 3,
    nibfin: hostSource,
    host: hosts.complete,
    latestImage: { ref: nibfinHost.image },
    repo,
    issues: [],
    permission: 'WRITE',
    registered: true,
    registration,
    lastJob: records[0],
    nibfinRepos,
    ...over,
  }
}

// workerRepoView is the repository view's status of acme/app, registered with
// the Worker; its last job failed and nibfin-host's image is not the latest.
export function workerRepoView(over: Record<string, unknown> = {}) {
  return repoView('github.com/acme/app', {
    host: hosts.busy,
    latestImage: { ref: 'ghcr.io/acme/nibfin@sha256:ffff' },
    issues: workerRepos[0].issues,
    lastJob: records[1],
    nibfinRepos: [{ repo: 'acme/app', url: 'https://github.com/acme/app', visibility: 'PRIVATE', permission: 'WRITE' }],
    ...over,
  })
}

// longRepo is an OWNER/REPO without a break opportunity on a phone.
const longRepo = 'acme-platform-infrastructure/shared-terraform-modules-and-runbooks'

// platformIssues is a large generated graph: eight chains six deep, a wide
// layer on one foundation Issue, cross-repository and closed blockers, Issues
// blocked by several chain ends, two cycles, an unread blocker list and
// Issues without dependencies. A few titles and one blocker's OWNER/REPO are
// long unbroken tokens, such as file paths.
function platformIssues() {
  const r = 'acme/platform'
  const own = (n: number, state: 'OPEN' | 'CLOSED' = 'OPEN') => blocker(r, n, `Platform task ${n}`, state)
  const out: ReturnType<typeof issue>[] = []
  out.push(issue(r, 1, 'Platform foundation: shared service skeleton', []))
  out.push(issue(r, 2, 'Second foundation: configuration loader', [own(400, 'CLOSED')]))
  for (let n = 3; n <= 9; n++) out.push(issue(r, n, `Housekeeping task ${n}`, []))
  for (let c = 0; c < 8; c++) {
    for (let i = 0; i < 6; i++) {
      const n = 10 + c * 6 + i
      const blockers: Blocker[] = []
      if (i > 0) blockers.push(own(n - 1))
      else if (c % 2 === 0) blockers.push(own(1))
      else if (c === 3) blockers.push(blocker(longRepo, 203, 'Provision infrastructure/terraform/modules/object-storage-bucket/main.tf'))
      else blockers.push(blocker('acme/infra', 200 + c, `Infra prerequisite ${200 + c}`))
      if (i === 2 && c % 3 === 0) blockers.push(own(500 + c, 'CLOSED'))
      out.push(issue(r, n, `Chain ${c + 1} step ${i + 1}: ${['design', 'schema', 'service', 'API', 'client', 'rollout'][i]}`, blockers))
    }
  }
  for (let n = 60; n < 100; n++) {
    const blockers = [own(1)]
    if (n % 5 === 0) blockers.push(own(2))
    out.push(issue(r, n, n === 60 ? 'Wide layer task 60: templates/workflows/nibfin-shared-runner.yml.tmpl' : `Wide layer task ${n}`, blockers))
  }
  for (let n = 100; n < 120; n++) {
    const a = 15 + ((n - 100) % 8) * 6
    const b = 15 + ((n - 97) % 8) * 6
    out.push(issue(r, n, `Integration ${n} across chains`, [own(a), own(b)]))
  }
  out.push(issue(r, 120, 'Cycle A: billing waits on invoices', [own(121)]))
  out.push(issue(r, 121, 'Cycle A: invoices wait on billing', [own(120)]))
  out.push(issue(r, 122, 'Cycle B: first', [own(123)]))
  out.push(issue(r, 123, 'Cycle B: second', [own(124)]))
  out.push(issue(r, 124, 'Cycle B: third', [own(122)]))
  out.push(issue(r, 125, 'Blockers of this Issue could not be read', undefined, { blockedByError: error('github_error', 'blocked-by of #125: HTTP 502') }))
  out.push(issue(r, 126, 'Standalone: split dashboard/src/components/operation/operation-items.tsx', []))
  for (let n = 127; n <= 150; n++) out.push(issue(r, n, `Standalone improvement ${n}`, []))
  return out
}

export const platform = platformIssues()

// edgeCount is the number of distinct dependent → blocker pairs with an
// open blocker: the drawn edges. Closed blockers collapse into markers.
export function edgeCount(issues: { number: number; blockedBy?: Blocker[] }[], repo: string): number {
  const pairs = new Set<string>()
  for (const i of issues) for (const b of i.blockedBy ?? []) if (b.state === 'OPEN') pairs.add(`${repo}#${i.number}>${b.repo}#${b.number}`.toLowerCase())
  return pairs.size
}

// outsideCount is the number of distinct blockers in the given state that
// are not listed: open ones are drawn as context, closed ones collapsed.
export function outsideCount(issues: { number: number; blockedBy?: Blocker[] }[], repo: string, state: Blocker['state'] = 'OPEN'): number {
  const listed = new Set(issues.map((i) => `${repo}#${i.number}`.toLowerCase()))
  const out = new Set<string>()
  for (const i of issues) for (const b of i.blockedBy ?? []) if (b.state === state) out.add(`${b.repo}#${b.number}`.toLowerCase())
  return [...out].filter((k) => !listed.has(k)).length
}

const appIssues = [
  issue('acme/app', 101, 'Add CSV export to the reports page', [
    blocker('acme/app', 99, 'Reports API returns paged rows'),
    blocker('acme/app', 98, 'Old report layout', 'CLOSED'),
  ]),
  issue('acme/app', 99, 'Reports API returns paged rows', [blocker('acme/infra', 12, 'Object storage bucket for exports')]),
  issue('acme/app', 102, 'Fix timezone handling in the nightly scheduler', []),
]

export const corpRepos = [
  { repo: 'corp/api', url: `${ghe}/corp/api`, visibility: 'INTERNAL', permission: 'ADMIN' },
  { repo: 'corp/web', url: `${ghe}/corp/web`, visibility: 'PRIVATE', permission: 'WRITE' },
]

// repoStatus answers the repository reads by the repo the page sends.
export const repoStatus: Record<string, { result: unknown }> = {
  'github.com/acme/platform': { result: repoView('github.com/acme/platform', { issues: platform }) },
  'github.com/acme/app': { result: repoView('github.com/acme/app', { issues: appIssues, permission: 'ADMIN' }) },
  'github.com/acme/docs': {
    result: repoView('github.com/acme/docs', {
      latestImage: { ref: 'ghcr.io/acme/nibfin@sha256:ffff' },
      lastJob: records[1],
      permission: 'READ',
      issues: [issue('acme/docs', 7, 'Rewrite the getting started guide', [])],
      nibfinRepos: null,
      nibfinReposError: error('github_error', 'listing the repositories of the account: HTTP 503'),
    }),
  },
  'github.com/acme/infra': {
    result: repoView('github.com/acme/infra', {
      registered: undefined,
      registration: undefined,
      registeredError: error('worker_error', 'reading the registrations of the Nibfin Worker: HTTP 502'),
      lastJob: undefined,
      lastJobError: error('worker_error', 'reading the status of the Nibfin Worker: HTTP 502'),
      permission: null,
      permissionError: error('github_error', 'repository acme/infra: timeout after 10s'),
      issues: null,
      issuesError: error('github_error', 'listing the Issues of acme/infra: HTTP 502'),
    }),
  },
  // Its host's nibfin-host could not be read.
  'github.com/acme/site': {
    result: repoView('github.com/acme/site', { nibfin: gistSource('unknown'), host: hosts.machineStopped, lastJob: undefined, permission: 'READ', issues: [] }),
  },
  'acme/new': {
    result: repoView('github.com/acme/new', { registered: false, registration: undefined, lastJob: undefined, permission: 'ADMIN', issues: [] }),
  },
  'ghe.example.test/corp/api': {
    result: repoView('ghe.example.test/corp/api', {
      nibfinRepos: corpRepos,
      issues: [
        issue('corp/api', 5, 'Rate limit the public endpoints', [blocker('corp/web', 2, 'Shared gateway config', 'OPEN', ghe)], {}, ghe),
      ],
    }),
  },
  'ghe.example.test/corp/web': { result: repoView('ghe.example.test/corp/web', { nibfinRepos: corpRepos, issues: [] }) },
}
