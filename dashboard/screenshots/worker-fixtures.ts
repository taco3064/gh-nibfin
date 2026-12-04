import { hosts, personView, repos } from './person-fixtures'

// Fictional status bodies of status's Worker path, for the review screenshots
// (worker-path.spec.ts) and the website's Dashboard images (docs.spec.ts): a
// connected nibfin-host with three slots and the Nibfin Worker it serves. None
// of it names a real account, host, Worker or job.

export const workerURL = 'https://nibfin-1001.acme-dev.workers.dev'
const job = '0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11'
export const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString()

export const nibfinHost = {
  installed: true,
  service: 'active',
  image: 'ghcr.io/acme/nibfin@sha256:4f2a9c0e7d1b3a5c6e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d',
  worker: workerURL,
  name: 'octo-laptop',
  link: { state: 'connected', since: ago(300) },
  slots: [
    { provider: 'claude', total: 2, busy: 1 },
    { provider: 'codex', total: 1, busy: 0 },
  ],
  jobs: [{ id: job, repo: 'acme/app', issue: 101, stage: 'deliver', provider: 'claude', state: 'running', startedAt: ago(42) }],
}

export const records = [
  { repo: 'acme/app', issue: 101, stage: 'shape', host: 'octo-laptop', startedAt: ago(600), endedAt: ago(560), result: 'success' },
  { repo: 'acme/app', issue: 102, stage: 'scope', host: 'octo-laptop', startedAt: ago(590), endedAt: ago(520), result: 'JOB_FAILED' },
  { repo: 'acme/docs', issue: 7, stage: 'deliver', host: 'octo-laptop', startedAt: ago(300), endedAt: ago(200), result: 'success' },
  { repo: 'acme/docs', issue: 8, stage: 'review', host: 'build-box', startedAt: ago(100), endedAt: ago(90), result: 'success' },
]

export const hostSource = {
  path: 'worker',
  source: 'host',
  host: 'present',
  workers: [
    {
      url: workerURL,
      owner: 'acme',
      ownerType: 'Organization',
      queue: { queued: 3, running: 1, hostsOnline: 2, hostsTotal: 3 },
      hosts: [
        { name: 'octo-laptop', login: 'octo-dev', online: true, slots: { claude: 2, codex: 1 }, busy: 1 },
        { name: 'build-box', login: 'octo-dev', online: true, slots: { claude: 4 }, busy: 0 },
      ],
      records,
      repos: [
        { repo: 'acme/app', by: 'octo-dev', at: ago(10_000), worker: workerURL },
        { repo: 'acme/docs', by: 'octo-dev', at: ago(9_000), worker: workerURL },
      ],
    },
  ],
}

// workerRepos are the person view's repositories with jobs instead of runs.
const workerRepos = repos.map((r) => ({
  ...r,
  image: undefined,
  issues: (r.issues ?? []).map((i) => ({
    ...i,
    runs: [],
    jobs:
      i.number === 101
        ? [
            { stage: 'deliver', state: 'running', startedAt: ago(42), id: job },
            { stage: 'shape', state: 'done', result: 'success', host: 'octo-laptop', startedAt: ago(600), endedAt: ago(560) },
          ]
        : [],
  })),
}))

export function workerView(nibfin: unknown, host: unknown) {
  return personView({ schemaVersion: 2, nibfin, host, repos: workerRepos, latestImage: { ref: nibfinHost.image } })
}

// workerRepoView is the repository view's status of acme/app, registered with
// the Worker; its last job failed and nibfin-host's image is not the latest.
export function workerRepoView(over: Record<string, unknown> = {}) {
  return {
    schemaVersion: 2,
    nibfin: hostSource,
    host: { ...hosts.complete, runners: { runners: [] }, nibfinHost },
    latestImage: { ref: 'ghcr.io/acme/nibfin@sha256:ffff' },
    repo: 'github.com/acme/app',
    issues: workerRepos[0].issues,
    permission: 'WRITE',
    registered: true,
    registration: { repo: 'acme/app', by: 'octo-dev', at: ago(10_000), worker: workerURL },
    lastJob: records[1],
    nibfinRepos: [{ repo: 'acme/app', url: 'https://github.com/acme/app', visibility: 'PRIVATE', permission: 'WRITE', execution: null }],
    ...over,
  }
}
