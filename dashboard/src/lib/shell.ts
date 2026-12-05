// Pure logic of the Dashboard shell: the views, the landing rule and the
// freshness of the data.

import { noLocalRunner } from '@/lib/nibfin'
import type { PersonView } from '@/lib/status'

export type View = 'person' | 'repo' | 'runner'

export const views: readonly View[] = ['person', 'repo', 'runner']

export const viewLabels: Record<View, string> = {
  person: 'Person',
  repo: 'Repositories',
  runner: 'Runners',
}

// noRunner is the onboarding rule (Proposal R9.18): no nibfin-host on this
// host or none with a slot, never a host that could not be read.
export function noRunner(view: Pick<PersonView, 'nibfin' | 'host'>): boolean {
  return noLocalRunner(view)
}

// landingView is the view the shell opens on: the runner view when this host
// has no Runner yet, the person view otherwise.
export function landingView(view: PersonView): View {
  return noRunner(view) ? 'runner' : 'person'
}

export const staleAfterMs = 5 * 60 * 1000

export interface Freshness {
  stale: boolean
  // staleAt is the time in ms the data turns stale.
  staleAt: number
}

// freshness tells whether data read at readAt is stale at now (both in ms).
export function freshness(readAt: number, now: number): Freshness {
  return { stale: now - readAt >= staleAfterMs, staleAt: readAt + staleAfterMs }
}
