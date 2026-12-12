// Fictional person-view status bodies for the shell screenshots. None of it
// names a real repository, account or run. They follow status.PersonView in
// schema/status.schema.json.

import { ago, gistSource, hostSource, jobID, nibfinHost } from './worker-fixtures'

const gh = 'https://github.com'
const error = (code: string, message: string) => ({ code, message })
export const issueURL = (repo: string, n: number) => `${gh}/${repo}/issues/${n}`

function issue(repo: string, number: number, title: string, labels: string[], over: Record<string, unknown> = {}) {
  return {
    number,
    title,
    url: issueURL(repo, number),
    labels,
    pause: labels.includes('pause'),
    pending: labels.includes('pending'),
    createdAt: '2026-11-02T09:00:00Z',
    blockedBy: [],
    runs: [],
    jobs: [],
    ...over,
  }
}

const machine = { describe: 'podman machine nibfin-dev', machine: 'nibfin-dev', vmType: 'applehv', running: true }
const hostMemory = { totalKB: 16_303_136, availableKB: 5_452_596 }
const used = { limitKB: hostMemory.totalKB, usedKB: hostMemory.totalKB - hostMemory.availableKB }
// memory is a podman machine's, which is its budget; localMemory the local
// Linux host's with the slice that limits its stations.
const memory = { ...hostMemory, budget: { kind: 'machine', ...used } }
const localMemory = { ...hostMemory, budget: { kind: 'slice', slice: 'nibfin.slice', limitKB: 12_227_352, usedKB: 3_145_728 } }
const loggedIn = [
  { provider: 'claude', loggedIn: true },
  { provider: 'codex', loggedIn: false },
]
const hostOK = { describe: 'local podman', running: true }
const stoppedErr = error('machine_stopped', 'podman machine nibfin-dev is stopped; status does not start it')

// idle is a connected nibfin-host with two free concurrent jobs of claude.
const idle = { ...nibfinHost, shared: { total: 2, busy: 0 }, jobsAuto: false, slots: [{ provider: 'claude', total: 2, busy: 0 }], jobs: [] }

// longMachine and longHost are names without a break opportunity on a phone.
export const longMachine = 'nibfin_machine_for_the_platform_infrastructure_team'
export const longHost = 'github.platforminfrastructureengineering.example.test'

export const longRepo = 'acme-developer-tooling/repository-maintenance-scripts'

export const hosts = {
  complete: { host: hostOK, memory: localMemory, providers: loggedIn, nibfinHost: idle },
  // busy runs a deliver job on acme/app#101, which the person view lists.
  busy: { host: machine, memory, providers: loggedIn, nibfinHost },
  // longNames is a host whose machine name is long.
  longNames: {
    host: { describe: `podman machine ${longMachine}`, machine: longMachine, vmType: 'wsl', running: true },
    memory,
    providers: loggedIn,
    nibfinHost: idle,
  },
  // noSlots has a nibfin-host without a provider.
  noSlots: { host: hostOK, memory: localMemory, providers: loggedIn, nibfinHost: { ...idle, shared: undefined, slots: [] } },
  // absent has no nibfin-host.
  absent: { host: hostOK, memory, providers: loggedIn, nibfinHost: { installed: false, slots: [], jobs: [] } },
  machineStopped: {
    host: { ...machine, running: false },
    memory: { totalKB: 0, availableKB: 0, error: stoppedErr },
    providers: [
      { provider: 'claude', loggedIn: false, error: stoppedErr },
      { provider: 'codex', loggedIn: false, error: stoppedErr },
    ],
    nibfinHost: { installed: null, slots: [], jobs: [], error: stoppedErr },
  },
}

// nibfinOf is how status read a host: from its nibfin-host, or from the
// record gist when it has none or could not be read.
function nibfinOf(host: { nibfinHost: { installed: boolean | null } }) {
  const installed = host.nibfinHost.installed
  return installed ? hostSource : gistSource(installed === null ? 'unknown' : 'absent')
}

export const repos = [
  {
    repo: 'acme/app',
    permission: 'TRIAGE',
    issues: [
      issue('acme/app', 101, 'Add CSV export to the reports page', ['scope', 'shaped'], {
        jobs: [{ stage: 'deliver', state: 'running', startedAt: ago(42), id: jobID }],
      }),
      issue('acme/app', 102, 'Fix timezone handling in the nightly scheduler', ['scope', 'pause']),
      issue(
        'acme/app',
        104,
        'Replace the legacy authentication middleware with the shared session library across every service endpoint',
        ['scope', 'shaped', 'delivered', 'pending'],
        { pendingComment: `${issueURL('acme/app', 104)}#issuecomment-5001` },
      ),
    ],
  },
  {
    repo: 'acme/docs',
    permission: 'READ',
    issues: [
      // Nibfin repairs it itself: pending, but not counted in Needs you.
      issue('acme/docs', 7, 'Rewrite the getting started guide', ['scope', 'pending'], {
        pendingComment: `${issueURL('acme/docs', 7)}#issuecomment-5101`,
        repair: {
          state: 'repairing',
          reason: 'CI failed on a flaky link check; the repair stage reruns it.',
          category: 'CI failure',
          record: `${issueURL('acme/docs', 7)}#issuecomment-5102`,
        },
      }),
    ],
  },
  {
    repo: 'acme/infra',
    permission: 'WRITE',
    issues: [issue('acme/infra', 12, 'Object storage bucket for exports', ['scope', 'shaped', 'pause'])],
  },
  {
    repo: 'acme/legacy',
    permission: null,
    permissionError: error('github_error', 'repository acme/legacy: timeout after 10s'),
    issues: [issue('acme/legacy', 3, 'Archive the old billing service', ['scope'])],
  },
  {
    repo: 'acme/mobile',
    permission: 'MAINTAIN',
    issues: [issue('acme/mobile', 41, 'Offline mode: cache in mobile/src/storage/offline-cache-repository.ts', ['scope'])],
  },
  { repo: 'acme/site', permission: 'WRITE', issues: [issue('acme/site', 5, 'New pricing page', ['scope', 'shaped'])] },
  // A long OWNER/REPO and a title with a path: unbroken tokens that wrap
  // inside their card on a phone.
  {
    repo: longRepo,
    permission: 'ADMIN',
    issues: [issue(longRepo, 9, 'Lint rule in tools/lint/rules/no-restricted-relative-imports.ts', [])],
  },
]

// nibfinRepos are the account's repositories on github.com that use Nibfin.
export const nibfinRepos = [
  { repo: 'acme/app', url: `${gh}/acme/app`, visibility: 'PRIVATE', permission: 'ADMIN' },
  { repo: 'acme/docs', url: `${gh}/acme/docs`, visibility: 'PUBLIC', permission: 'WRITE' },
  { repo: 'acme/infra', url: `${gh}/acme/infra`, visibility: 'INTERNAL', permission: 'MAINTAIN' },
  { repo: 'acme/platform', url: `${gh}/acme/platform`, visibility: 'PRIVATE', permission: 'WRITE' },
  { repo: 'acme/site', url: `${gh}/acme/site`, visibility: 'PUBLIC', permission: 'READ' },
]

export function personView(over: Record<string, unknown> & { host?: { nibfinHost: { installed: boolean | null } } } = {}) {
  const host = over.host ?? hosts.complete
  return {
    schemaVersion: 3,
    nibfin: nibfinOf(host),
    host,
    latestImage: { error: error('github_error', 'latest release of acme/nibfin: rate limited') },
    githubHost: 'github.com',
    user: 'octo-dev',
    repos,
    truncated: false,
    nibfinRepos,
    ...over,
  }
}

// workerRepos are repos whose running job's Issue also has a finished one.
export const workerRepos = repos.map((r) => ({
  ...r,
  issues: r.issues.map((i) =>
    i.url === issueURL('acme/app', 101)
      ? { ...i, jobs: [...(i.jobs as unknown[]), { stage: 'shape', state: 'done', result: 'success', host: 'octo-laptop', startedAt: ago(600), endedAt: ago(560) }] }
      : i,
  ),
}))

// workerView is the person view of a connected host that runs a job.
export function workerView() {
  return personView({ host: hosts.busy, repos: workerRepos, latestImage: { ref: nibfinHost.image } })
}

function done(minutesAgo: number, result: string) {
  return { stage: 'deliver', state: 'done', result, host: 'octo-laptop', startedAt: ago(minutesAgo), endedAt: ago(minutesAgo - 20) }
}

// runRepos are repos with mixed jobs for the summary tiles: succeeded,
// failed and running, all read in full.
export const runRepos = repos.map((r) => ({
  ...r,
  issues: r.issues.map((i) => {
    const extra: Record<string, unknown[]> = {
      'acme/app#102': [done(300, 'JOB_FAILED'), done(200, 'success')],
      'acme/docs#7': [done(500, 'success'), done(400, 'success'), done(100, 'JOB_TIMED_OUT'), done(60, 'ISSUE_CLOSED')],
      'acme/infra#12': [{ stage: 'shape', state: 'running', startedAt: ago(5) }],
    }
    const more = extra[`${r.repo}#${i.number}`]
    return more ? { ...i, jobs: [...(i.jobs as unknown[]), ...more] } : i
  }),
}))
