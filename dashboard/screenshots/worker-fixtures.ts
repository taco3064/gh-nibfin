// Fictional nibfin-host and Nibfin Worker data of the status bodies: a
// connected nibfin-host with three concurrent jobs and the Worker it serves, and what
// status reads without one. None of it names a real account, host, Worker or
// job.

export const workerURL = 'https://nibfin.example.workers.dev'
export const build = '3b1f9c0e7d1b3a5c6e8f9a0b1c2d3e4f5a6b7c8d'
export const jobID = '0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11'
export const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString()

export const nibfinHost = {
  installed: true,
  service: 'active',
  image: 'ghcr.io/acme/nibfin@sha256:4f2a9c0e7d1b3a5c6e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d',
  worker: workerURL,
  name: 'octo-laptop',
  link: { state: 'connected', since: ago(300) },
  shared: { total: 3, busy: 1 },
  jobsAuto: true,
  slots: [
    { provider: 'claude', total: 3, busy: 1 },
    { provider: 'codex', total: 3, busy: 0 },
  ],
  verification: { total: 2, busy: 1 },
  jobs: [{ id: jobID, repo: 'acme/app', issue: 101, stage: 'deliver', provider: 'claude', state: 'running', startedAt: ago(42) }],
}

export const records = [
  { repo: 'acme/app', issue: 101, stage: 'shape', host: 'octo-laptop', startedAt: ago(600), endedAt: ago(560), result: 'success' },
  { repo: 'acme/app', issue: 102, stage: 'scope', host: 'octo-laptop', startedAt: ago(590), endedAt: ago(520), result: 'JOB_FAILED' },
  { repo: 'acme/docs', issue: 7, stage: 'deliver', host: 'octo-laptop', startedAt: ago(300), endedAt: ago(200), result: 'success' },
  { repo: 'acme/docs', issue: 8, stage: 'review', host: 'build-box', startedAt: ago(100), endedAt: ago(90), result: 'success' },
  { repo: 'acme/docs', issue: 9, stage: 'shape', host: 'build-box', startedAt: ago(80), endedAt: ago(70), result: 'ISSUE_CLOSED' },
]

export const hostSource = {
  path: 'worker',
  source: 'host',
  host: 'present',
  build,
  workers: [
    {
      url: workerURL,
      installation: 1001,
      owner: 'acme',
      ownerType: 'Organization',
      queue: { queued: 3, running: 2, hostsOnline: 2, hostsTotal: 3, verification: { total: 3, busy: 1 } },
      hosts: [
        { name: 'octo-laptop', login: 'octo-dev', online: true, slots: { claude: 2, codex: 1 }, busy: 1, verification: 2 },
        { name: 'build-box', login: 'octo-dev', online: true, slots: { claude: 4 }, busy: 0 },
        { name: 'old-workstation-in-the-meeting-room', login: 'hubot-dev', online: false, slots: {}, busy: 1 },
      ],
      records,
      jobs: [
        { repo: 'acme/app', issue: 101, stage: 'deliver', state: 'running', host: 'octo-laptop', online: true },
        { repo: 'acme/app', issue: 104, stage: 'deliver', state: 'running', host: 'old-workstation-in-the-meeting-room', online: false, waiting: 'HOST_OFFLINE' },
        { repo: 'acme/app', issue: 104, stage: 'route', state: 'queued', waiting: 'EARLIER_JOB' },
        { repo: 'acme/documentation-and-examples', sha: '4f2a9c0e7d1b3a5c6e8f9a0b1c2d3e4f5a6b7c8d', stage: 'route', state: 'queued', waiting: 'NO_HOST' },
        { repo: 'acme/docs', issue: 9, stage: 'scope', state: 'queued', waiting: 'A_REASON_FROM_A_LATER_WORKER' },
      ],
      diagnostics: [
        { repo: 'acme/documentation-and-examples', code: 'OFFLINE_REQUEUE_INVALID', message: 'offlineRequeueMinutes in .nibfin/settings.json must be a whole number of minutes, 1 or more. The default of 60 minutes applies.' },
      ],
      repos: [
        { repo: 'acme/app', by: 'octo-dev', at: ago(10_000), worker: workerURL },
        { repo: 'acme/docs', by: 'octo-dev', at: ago(9_000), worker: workerURL },
      ],
    },
  ],
}

// stopped is why a stopped podman machine's nibfin-host could not be read.
export const stopped = { code: 'machine_stopped', message: 'podman machine nibfin-dev is stopped; status does not start it; start it (podman machine start) to see nibfin-host' }

// gistSource is what status reads without this host's nibfin-host: the
// user's installations and registrations.
export const gistSource = (host: 'absent' | 'unknown') => ({
  path: 'worker',
  source: 'gist',
  host,
  ...(host === 'unknown' ? { hostError: stopped } : {}),
  note:
    host === 'absent'
      ? "this machine has no station yet; run gh nibfin station add to see the job records, the queued and running jobs and the Worker's diagnostics"
      : `this machine's nibfin-host could not be read: ${stopped.message}; the Nibfin job records and queue details need it`,
  build,
  workers: [
    {
      url: workerURL,
      installation: 1001,
      owner: 'acme',
      ownerType: 'Organization',
      ...(host === 'absent'
        ? { queue: { queued: 2, running: 1, hostsOnline: 1, hostsTotal: 2 } }
        : { queueError: { code: 'machine_stopped', message: 'the Nibfin queue could not be read' } }),
      statusError: { code: host === 'absent' ? 'host_missing' : 'machine_stopped', message: 'the Nibfin job records need this machine’s nibfin-host' },
      repos: [{ repo: 'acme/app', by: 'octo-dev', worker: workerURL }],
    },
  ],
})
