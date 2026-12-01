// The Runner cards of the Live page, from the Owner's Nibfin Worker's
// read-only counts (Proposal R9.42, R9.57). A card names a Runner only by
// its place in the list: the counts carry no host, Runner, repository or
// Issue name, and none is ever shown (R9.11).

import type { LiveRunners } from '@/worker/messages'

export type RunnerState = 'busy' | 'idle'

export interface RunnerCard {
  key: string
  // label is "Runner N", by the card's place: busy slots first.
  label: string
  state: RunnerState
  // provider is the agent provider the slot runs.
  provider: string
}

// runnerCards gives one card per slot of the online hosts: each provider's
// busy slots, then its idle ones, providers in the Worker's order. An
// offline host's slots are unknown, so it has no card.
export function runnerCards(runners: LiveRunners): RunnerCard[] {
  const busy: RunnerCard[] = []
  const idle: RunnerCard[] = []
  for (const s of runners.slots) {
    const b = Math.min(s.busy, s.total)
    for (let i = 0; i < s.total; i++) {
      const card = { key: `${s.provider}:${i}`, label: '', state: (i < b ? 'busy' : 'idle') as RunnerState, provider: s.provider }
      ;(i < b ? busy : idle).push(card)
    }
  }
  return [...busy, ...idle].map((c, i) => ({ ...c, label: `Runner ${i + 1}` }))
}

export interface Counts {
  total: number
  busy: number
  idle: number
  // offlineHosts are the hosts registered but not connected.
  offlineHosts: number
}

export function capacityCounts(runners: LiveRunners, cards: RunnerCard[]): Counts {
  return {
    total: cards.length,
    busy: cards.filter((c) => c.state === 'busy').length,
    idle: cards.filter((c) => c.state === 'idle').length,
    offlineHosts: Math.max(0, runners.total - runners.online),
  }
}
