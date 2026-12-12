// Numbers of the In practice results panel, derived from the Live Summary.

import type { Summary } from '@/worker/messages'

export interface PracticeCounts {
  delivered: number | null
  failures: number | null
  duplicates: number | null
  stuck: number | null
}

const count = (value: number | null | undefined): number | null => (typeof value === 'number' && Number.isFinite(value) ? value : null)

// practiceCounts reads the four counts. A field a Worker does not send
// (an older Worker) or has not read yet is null, never 0.
export function practiceCounts(summary?: Summary): PracticeCounts {
  return {
    delivered: count(summary?.delivered),
    failures: count(summary?.failures),
    duplicates: count(summary?.duplicates),
    stuck: count(summary?.stuck),
  }
}

// breakRate is the self-found failures divided by the delivered Issues.
// It is null when either count is unknown or nothing was delivered.
// Duplicate reports are never part of it.
export function breakRate(failures: number | null | undefined, delivered: number | null | undefined): number | null {
  const f = count(failures)
  const d = count(delivered)
  if (f === null || d === null || d <= 0) return null
  return f / d
}

// percentText writes a rate as "8.8%" (one decimal under 10%, whole
// numbers above) and an unknown rate as "—".
export function percentText(rate: number | null): string {
  if (rate === null || !Number.isFinite(rate)) return '—'
  const percent = rate * 100
  return percent < 10 ? `${percent.toFixed(1)}%` : `${Math.round(percent)}%`
}
