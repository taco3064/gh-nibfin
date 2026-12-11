// The Runner cards of the Live page, from the Owner's Nibfin Worker's
// read-only state (Proposal R9.42, R9.57). A card names a Runner only by
// its place in the list: the data carries no host or Runner name, and none
// is ever shown (R9.11).

import type { LiveRunners, RunnerJob } from '@/worker/messages'

export type RunnerState = 'busy' | 'idle'

export interface RunnerCard {
  key: string
  // label is "Job N", by the card's place: busy cards first.
  label: string
  state: RunnerState
  // provider is the agent provider of the card's job; in the data of an
  // older Worker every card has one.
  provider?: string
  // job is the work of a busy slot, absent when the Worker reported none.
  job?: RunnerJob
}

// runnerCards gives one card per concurrent job of the online hosts, the
// busy ones first. With the shared count the busy cards take the jobs in
// order; a busy count above the total shows only that many cards. An offline
// host's count is unknown, so it has no card; extra jobs are ignored and a
// busy card beyond the list has none.
export function runnerCards(runners: LiveRunners): RunnerCard[] {
  const { shared } = runners
  if (!shared) return providerCards(runners)
  return Array.from({ length: shared.total }, (_, i): RunnerCard => {
    const card: RunnerCard = { key: `job:${i}`, label: `Job ${i + 1}`, state: i < shared.busy ? 'busy' : 'idle' }
    const job = i < shared.busy ? runners.jobs?.[i] : undefined
    if (job) {
      card.job = job
      card.provider = job.provider
    }
    return card
  })
}

// providerCards reads the older form, counted per provider: each provider's
// busy slots, then its idle ones, providers in the Worker's order.
// Each provider's jobs go to its busy cards in order.
function providerCards(runners: LiveRunners): RunnerCard[] {
  const busy: RunnerCard[] = []
  const idle: RunnerCard[] = []
  for (const s of runners.slots) {
    const b = Math.min(s.busy, s.total)
    const jobs = runners.jobs?.filter((j) => j.provider === s.provider) ?? []
    for (let i = 0; i < s.total; i++) {
      const card: RunnerCard = { key: `${s.provider}:${i}`, label: '', state: i < b ? 'busy' : 'idle', provider: s.provider }
      if (i < b && jobs[i]) card.job = jobs[i]
      ;(i < b ? busy : idle).push(card)
    }
  }
  return [...busy, ...idle].map((c, i) => ({ ...c, label: `Job ${i + 1}` }))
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
