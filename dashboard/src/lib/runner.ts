// Pure logic of the station view: memory in GiB and the budget it shows,
// elapsed and clock times, the time axis of the last 24 hours, and the provider an operation dialog opens
// with. It names no argument: the preset is found through the schema's
// allowed values.

import { accessOf } from '@/lib/issue'
import { fieldsOf, type Command, type Values } from '@/lib/operation'
import { ownerRepo, type ApiError, type HostJob, type MemoryReport, type RepoPermission, type StatusIssue } from '@/lib/status'
import type { RepoStatus } from '@/lib/use-repo-status'

export type LabelTone = 'neutral' | 'info' | 'success' | 'warning' | 'danger'

export interface Label {
  text: string
  tone: LabelTone
}

// gib shows kB as GiB with one decimal.
export function gib(kb: number): string {
  return `${(kb / 1024 / 1024).toFixed(1)} GiB`
}

// providerPreset is the initial value that picks provider in command's
// dialog: the first field whose allowed values hold it. A command without
// such a field gets no preset.
export function providerPreset(command: Command, provider: string): Values {
  const f = fieldsOf(command).find((x) => x.allowed.includes(provider))
  return f ? { [f.key]: provider } : {}
}

// elapsed shows the time from an ISO start to now as "1h 05m", "3m" or
// "<1m"; "" for an unreadable start.
export function elapsed(start: string | undefined, now: number): string {
  const t = start ? Date.parse(start) : NaN
  if (Number.isNaN(t)) return ''
  const m = Math.max(0, Math.floor((now - t) / 60_000))
  if (m < 1) return '<1m'
  if (m < 60) return `${m}m`
  return `${Math.floor(m / 60)}h ${String(m % 60).padStart(2, '0')}m`
}

// Tick is one time-axis mark, as a fraction of the window.
export interface Tick {
  x: number
  at: number
}

// hourTicks are the marks every step hours, on whole local hours, inside
// the window.
export function hourTicks(from: string, to: string, step = 6): Tick[] {
  const a = Date.parse(from)
  const b = Date.parse(to)
  if (Number.isNaN(a) || Number.isNaN(b) || b <= a) return []
  const d = new Date(a)
  d.setMinutes(0, 0, 0)
  if (d.getTime() < a) d.setHours(d.getHours() + 1)
  while (d.getHours() % step !== 0) d.setHours(d.getHours() + 1)
  const out: Tick[] = []
  for (; d.getTime() <= b; d.setHours(d.getHours() + step)) out.push({ x: (d.getTime() - a) / (b - a), at: d.getTime() })
  return out
}

// clock shows a time as 24-hour HH:MM in the viewer's time zone.
export function clock(ms: number): string {
  return new Date(ms).toLocaleTimeString('en-US', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
}

// usedFraction is the share of memory in use, 0 to 1, or null when the total
// is unknown.
export function usedFraction(m: { usedKB: number; totalKB: number }): number | null {
  if (!(m.totalKB > 0)) return null
  return Math.min(1, Math.max(0, m.usedKB / m.totalKB))
}

// MemoryView is the memory the station view and the summary tile show: the
// budget of the station's jobs, or the host's memory for data without one.
// kind names what limits it and hint explains a budget that is not applied.
export interface MemoryView {
  title: 'Memory budget' | 'Host memory'
  kind?: string
  hint?: string
  usedKB: number
  totalKB: number
}

// memoryView picks them: a failed read is its error, never a number, and
// null is memory that was not read.
export function memoryView(m: MemoryReport | undefined): MemoryView | { error: ApiError } | null {
  if (!m) return null
  if (m.error) return { error: m.error }
  const b = m.budget
  if (b?.error) return { error: b.error }
  if (!b) {
    return m.totalKB > 0 ? { title: 'Host memory', usedKB: Math.max(0, m.totalKB - m.availableKB), totalKB: m.totalKB } : null
  }
  if (!(b.limitKB > 0)) return null
  const view: MemoryView = { title: 'Memory budget', usedKB: b.usedKB, totalKB: b.limitKB }
  if (b.kind === 'slice') view.kind = b.slice || 'nibfin.slice'
  else if (b.kind === 'dedicated') view.kind = 'Dedicated host: no limit, host total'
  else if (b.kind === 'machine') view.kind = 'Podman machine'
  else {
    view.kind = 'Not limited'
    view.hint = 'No resource budget is applied here, so these are the host’s numbers. Before each agent run Nibfin checks that enough memory is free.'
  }
  return view
}

// SlotIssueView is what a busy slot shows of its job's Issue: none for a job
// without one, reading while the read is under way, failed with the error,
// missing when the read is complete but the Issue is not among the
// repository's open Issues, or found with the Issue as the shared Issue
// element takes it (repo is OWNER/REPO).
export type SlotIssueView =
  | { kind: 'none' }
  | { kind: 'reading' }
  | { kind: 'failed'; error: ApiError }
  | { kind: 'missing' }
  | { kind: 'found'; issue: StatusIssue; repo: string; access: RepoPermission }

// slotIssueView finds a busy slot's Issue in the read of its repository.
export function slotIssueView(job: HostJob, read: Pick<RepoStatus, 'data' | 'loading' | 'reading' | 'readError'>): SlotIssueView {
  if (!job.issue) return { kind: 'none' }
  const d = read.data
  if (d?.issuesError) return { kind: 'failed', error: d.issuesError }
  if (!d && read.readError) return { kind: 'failed', error: read.readError }
  if (!d || read.loading.has('issues')) return { kind: 'reading' }
  const issue = (d.issues ?? []).find((i) => i.number === job.issue)
  if (!issue) return { kind: 'missing' }
  return { kind: 'found', issue, repo: ownerRepo(d.repo), access: accessOf(d, read.loading) }
}
