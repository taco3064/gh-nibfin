// The read of the Owner's Nibfin Worker (Proposal R9.57): GET <url>/live,
// which takes no credential and answers the Runner counts and, when the
// Owner turned the details on, the work of the busy slots (nibfin-core
// src/worker/README.md). The URL comes from the NIBFIN_WORKER_URL secret
// and must be a Nibfin Worker URL; the GitHub token is never sent there,
// and a redirect is an error, so nothing is sent anywhere else.

import type { ApiError, LiveRunners, RunnerJob, SlotCount } from './messages'

// workerURLPattern is https://nibfin-<owner id>.<subdomain>.workers.dev.
export const workerURLPattern = /^https:\/\/nibfin-[1-9][0-9]*\.[a-z0-9-]+\.workers\.dev$/

// providerPattern is the lower-case name form of a provider and of a stage.
const providerPattern = /^[a-z0-9-]{1,32}$/

// repoPattern is owner/name as the Nibfin Worker accepts repository names
// (nibfin-core src/worker/registry.ts); a name of only dots is refused.
const repoPattern = /^[A-Za-z0-9][A-Za-z0-9-]{0,38}\/(?!\.+$)[A-Za-z0-9._-]{1,100}$/

export type OwnerAnswer = { ok: true; runners: Omit<LiveRunners, 'error'> } | { ok: false; error: ApiError }

// OwnerReader reads the Owner's Worker once.
export type OwnerReader = () => Promise<OwnerAnswer>

function count(v: unknown): number {
  return typeof v === 'number' && Number.isSafeInteger(v) && v >= 0 ? v : 0
}

function obj(v: unknown): Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {}
}

// parseJobs builds each valid entry of the jobs list from its known fields
// only, in the Worker's order, so no host or Runner name gets through. An
// invalid entry is dropped; a blank or non-text title is left out alone.
function parseJobs(list: unknown[]): RunnerJob[] {
  return list.flatMap((v) => {
    const { provider, repo, issue, title, stage } = obj(v)
    if (typeof provider !== 'string' || !providerPattern.test(provider)) return []
    if (typeof repo !== 'string' || !repoPattern.test(repo)) return []
    if (typeof issue !== 'number' || !Number.isSafeInteger(issue) || issue <= 0) return []
    if (typeof stage !== 'string' || !providerPattern.test(stage)) return []
    const job: RunnerJob = { provider, repo, issue, stage }
    if (typeof title === 'string' && title.trim() !== '') job.title = title
    return [job]
  })
}

// parseLive keeps only the counts and the job details of a GET /live
// answer: whatever else it holds, such as the build commit, is dropped.
// jobs is left out when the answer has no jobs list.
export function parseLive(body: unknown): Omit<LiveRunners, 'error'> {
  const b = obj(body)
  const hosts = obj(b.hosts)
  const slots: SlotCount[] = Object.entries(obj(b.slots))
    .filter(([p]) => providerPattern.test(p))
    .map(([provider, v]) => {
      const total = count(obj(v).total)
      return { provider, total, busy: Math.min(count(obj(v).busy), total) }
    })
    .sort((a, b) => (a.provider < b.provider ? -1 : a.provider > b.provider ? 1 : 0))
  const total = count(hosts.total)
  const out: Omit<LiveRunners, 'error'> = { online: Math.min(count(hosts.online), total), total, slots, queued: count(b.queued), running: count(b.running) }
  if (Array.isArray(b.jobs)) out.jobs = parseJobs(b.jobs)
  return out
}

// configMissing is the answer without a usable Worker URL; no request is
// made then.
export function configMissing(url: string | undefined): ApiError {
  return url
    ? { code: 'config_missing', message: 'NIBFIN_WORKER_URL is not a Nibfin Worker URL (https://nibfin-<owner id>.<subdomain>.workers.dev)' }
    : { code: 'config_missing', message: 'NIBFIN_WORKER_URL is not set, so the station capacity is not read' }
}

// ownerReader reads GET <url>/live with fetcher: no credential, no
// redirect followed.
export function ownerReader(url: string | undefined, fetcher: typeof fetch): OwnerReader {
  return async () => {
    if (!url || !workerURLPattern.test(url)) return { ok: false, error: configMissing(url) }
    const what = `GET ${url}/live`
    let res: Response
    try {
      res = await fetcher(`${url}/live`, { method: 'GET', redirect: 'manual', headers: { Accept: 'application/json' } })
    } catch (e) {
      return { ok: false, error: { code: 'worker_error', message: `${what}: no answer: ${e instanceof Error ? e.message : String(e)}` } }
    }
    if (res.status >= 300 && res.status < 400) {
      return { ok: false, error: { code: 'worker_error', message: `${what}: answered a redirect, which is not followed` } }
    }
    if (res.status !== 200) return { ok: false, error: { code: 'worker_error', message: `${what}: HTTP ${res.status}` } }
    try {
      return { ok: true, runners: parseLive(await res.json()) }
    } catch {
      return { ok: false, error: { code: 'worker_error', message: `${what}: the answer is not JSON` } }
    }
  }
}
