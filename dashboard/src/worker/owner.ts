// The read of the Owner's Nibfin Worker (Proposal R9.57): GET <url>/live,
// which takes no credential and answers counts only (nibfin-core
// src/worker/README.md). The URL comes from the NIBFIN_WORKER_URL secret
// and must be a Nibfin Worker URL; the GitHub token is never sent there,
// and a redirect is an error, so nothing is sent anywhere else.

import type { ApiError, LiveRunners, SlotCount } from './messages'

// workerURLPattern is https://nibfin-<owner id>.<subdomain>.workers.dev.
export const workerURLPattern = /^https:\/\/nibfin-[1-9][0-9]*\.[a-z0-9-]+\.workers\.dev$/

const providerPattern = /^[a-z0-9-]{1,32}$/

export type OwnerAnswer = { ok: true; runners: Omit<LiveRunners, 'error'> } | { ok: false; error: ApiError }

// OwnerReader reads the Owner's Worker once.
export type OwnerReader = () => Promise<OwnerAnswer>

function count(v: unknown): number {
  return typeof v === 'number' && Number.isSafeInteger(v) && v >= 0 ? v : 0
}

function obj(v: unknown): Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {}
}

// parseLive keeps only the counts of a GET /live answer: whatever else it
// holds, such as the build commit, is dropped.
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
  return { online: Math.min(count(hosts.online), total), total, slots, queued: count(b.queued), running: count(b.running) }
}

// configMissing is the answer without a usable Worker URL; no request is
// made then.
export function configMissing(url: string | undefined): ApiError {
  return url
    ? { code: 'config_missing', message: 'NIBFIN_WORKER_URL is not a Nibfin Worker URL (https://nibfin-<owner id>.<subdomain>.workers.dev)' }
    : { code: 'config_missing', message: 'NIBFIN_WORKER_URL is not set, so the Runner capacity is not read' }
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
