// Pure logic of the person view: the updates of its Issues and the counts of
// its summary tiles.

import { applyChanges, runBucket, runsView, stageOf, type Change, type RunBucket } from '@/lib/issue'
import type { PersonView, StatusIssue } from '@/lib/status'

// applyPersonChanges returns view with the confirmed changes applied to the
// Issues of every repository.
export function applyPersonChanges(view: PersonView, changes: readonly Change[]): PersonView {
  if (changes.length === 0 || !view.repos) return view
  return { ...view, repos: view.repos.map((r) => (r.issues ? { ...r, issues: applyChanges(r.issues, changes) } : r)) }
}

// keepSelection drops the selected Issue URLs that view no longer lists.
export function keepSelection(selected: ReadonlySet<string>, view: PersonView): Set<string> {
  const listed = new Set((view.repos ?? []).flatMap((r) => (r.issues ?? []).map((i) => i.url)))
  return new Set([...selected].filter((u) => listed.has(u)))
}

// replaceIssue returns view with repo's Issue of the same URL replaced by
// issue; a view that does not list it is returned unchanged.
export function replaceIssue(view: PersonView, repo: string, issue: StatusIssue): PersonView {
  let found = false
  const repos = (view.repos ?? []).map((r) => {
    if (r.repo.toLowerCase() !== repo.toLowerCase() || !r.issues?.some((i) => i.url === issue.url)) return r
    found = true
    return { ...r, issues: r.issues.map((i) => (i.url === issue.url ? issue : i)) }
  })
  return found ? { ...view, repos } : view
}

// needsYou reports whether an Issue waits for an answer of the person: it has
// pending while Nibfin is not repairing it itself (Proposal R9.52). A pending
// Issue whose repair state was not read still counts.
export function needsYou(issue: StatusIssue): boolean {
  return issue.pending && !repairing(issue)
}

// isPaused reports whether an Issue has pause and waits for no answer, so
// that no Issue is counted both as waiting and as paused.
export function isPaused(issue: StatusIssue): boolean {
  return issue.pause && !needsYou(issue)
}

// repairing reports whether Core's repair stage works on a pending Issue.
export function repairing(issue: StatusIssue): boolean {
  return issue.pending && issue.repair?.state === 'repairing'
}

function listed(view: PersonView): StatusIssue[] {
  return (view.repos ?? []).flatMap((r) => r.issues ?? [])
}

export interface StageCounts {
  total: number
  shape: number
  deliver: number
  // other is every listed Issue in neither stage, such as one already
  // labelled delivered, so the parts always add up to total.
  other: number
}

// stageCounts counts the listed Issues by their stage, from labels only.
export function stageCounts(view: PersonView): StageCounts {
  const out: StageCounts = { total: 0, shape: 0, deliver: 0, other: 0 }
  for (const i of listed(view)) {
    out.total++
    const s = stageOf(i.labels)
    if (s === 'shape') out.shape++
    else if (s === 'deliver') out.deliver++
    else out.other++
  }
  return out
}

// needsYouCount is the number of listed Issues that wait for an answer.
export function needsYouCount(view: PersonView): number {
  return listed(view).filter(needsYou).length
}

// pausedCount is the number of listed Issues that are paused.
export function pausedCount(view: PersonView): number {
  return listed(view).filter(isPaused).length
}

// repairingCount is the number of listed Issues Nibfin repairs itself that
// are not counted as paused either.
export function repairingCount(view: PersonView): number {
  return listed(view).filter((i) => repairing(i) && !i.pause).length
}

export interface RunCounts extends Record<RunBucket, number> {
  total: number
  // incomplete is true when the runs of some Issue failed to read, were
  // truncated or were not read: the counts are then a lower bound.
  incomplete: boolean
}

// runCounts counts the conclusions of the listed Issues' runs in the data.
export function runCounts(view: PersonView): RunCounts {
  const out: RunCounts = { total: 0, running: 0, succeeded: 0, failed: 0, skipped: 0, incomplete: false }
  for (const r of view.repos ?? []) {
    for (const i of r.issues ?? []) {
      // runsView takes the runs from the Issue's jobs.
      const v = runsView(i, r.repo)
      if (v.notes.length > 0) out.incomplete = true
      for (const run of v.runs) {
        out.total++
        out[runBucket(run)]++
      }
    }
  }
  return out
}

// IssueFilter names one of the two groups the person view can show alone.
export type IssueFilter = 'waiting' | 'paused'

const inFilter: Record<IssueFilter, (issue: StatusIssue) => boolean> = { waiting: needsYou, paused: isPaused }

// filterIssues keeps only the Issues of one group, and drops the repositories
// left without one.
export function filterIssues(view: PersonView, filter: IssueFilter): PersonView {
  const repos = (view.repos ?? [])
    .map((r) => ({ ...r, issues: (r.issues ?? []).filter(inFilter[filter]) }))
    .filter((r) => r.issues.length > 0)
  return { ...view, repos }
}
