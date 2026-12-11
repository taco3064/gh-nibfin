// Pure logic of the Dashboard shell: the views, the landing rule and the
// freshness of the data.

import { noLocalStation } from '@/lib/nibfin'
import type { PersonView } from '@/lib/status'

export type View = 'person' | 'repo' | 'station'

export const views: readonly View[] = ['person', 'repo', 'station']

export const viewLabels: Record<View, string> = {
  person: 'Person',
  repo: 'Repositories',
  station: 'Station',
}

// noStation is the onboarding rule (Proposal R9.18): no nibfin-host on this
// host or none with a job, never a host that could not be read.
export function noStation(view: Pick<PersonView, 'nibfin' | 'host'>): boolean {
  return noLocalStation(view)
}

// landingView is the view the shell opens on: the station view when this
// machine has no station yet, the person view otherwise.
export function landingView(view: PersonView): View {
  return noStation(view) ? 'station' : 'person'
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
