// Pure logic of the runner view: memory in GiB, elapsed and clock times, the
// time axis of the busy lanes, and the provider an operation dialog opens
// with. It names no argument: the preset is found through the schema's
// allowed values.

import { fieldsOf, type Command, type Values } from '@/lib/operation'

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

// freeFraction is the share of free memory, 0 to 1, or null when the total
// is unknown.
export function freeFraction(m: { totalKB: number; availableKB: number }): number | null {
  if (!(m.totalKB > 0)) return null
  return Math.min(1, Math.max(0, m.availableKB / m.totalKB))
}
