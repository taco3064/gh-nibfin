import { describe, expect, it } from 'vitest'

import {
  applyPersonChanges,
  filterIssues,
  isPaused,
  keepSelection,
  needsYou,
  needsYouCount,
  pausedCount,
  repairing,
  repairingCount,
  replaceIssue,
  runCounts,
  stageCounts,
} from '@/lib/person'
import type { PersonView, RepairState, RepoIssues, Run, StatusIssue } from '@/lib/status'

const err = { code: 'github_error', message: 'HTTP 502' }

function issue(url: string, labels: string[]): StatusIssue {
  return {
    number: 1,
    title: 't',
    url,
    labels,
    pause: labels.includes('pause'),
    pending: labels.includes('pending'),
    createdAt: '2026-11-01T00:00:00Z',
  }
}

const repo = (name: string, issues: StatusIssue[] | null): RepoIssues => ({
  repo: name,
  issues,
  permission: 'WRITE',
})

const view = (repos: RepoIssues[] | null): PersonView => ({
  host: { host: {}, memory: { totalKB: 0, availableKB: 0 }, providers: [] },
  latestImage: {},
  githubHost: 'github.com',
  repos,
  truncated: false,
  nibfinRepos: [],
})

describe('applyPersonChanges', () => {
  it('applies changes across repositories', () => {
    const v = view([
      repo('a/x', [issue('https://github.com/a/x/issues/1', ['scope']), issue('https://github.com/a/x/issues/2', ['scope'])]),
      repo('a/y', [issue('https://github.com/a/y/issues/3', ['scope', 'pause', 'pending'])]),
      repo('a/z', null),
    ])
    const next = applyPersonChanges(v, [
      { url: 'https://github.com/a/x/issues/2', result: 'paused' },
      { url: 'https://github.com/a/y/issues/3', result: 'resumed' },
    ])
    expect(next.repos![0].issues!.map((i) => i.pause)).toEqual([false, true])
    expect(next.repos![1].issues![0]).toMatchObject({ pause: false, pending: false, labels: ['scope'] })
    expect(next.repos![2].issues).toBeNull()
    expect(v.repos![0].issues![1].pause).toBe(false)
  })
  it('keeps the view for no changes', () => {
    const v = view(null)
    expect(applyPersonChanges(v, [])).toBe(v)
  })
})

describe('keepSelection', () => {
  it('drops URLs the view no longer lists', () => {
    const v = view([repo('a/x', [issue('u1', [])]), repo('a/y', null)])
    expect([...keepSelection(new Set(['u1', 'u2']), v)]).toEqual(['u1'])
    expect(keepSelection(new Set(['u1']), view(null)).size).toBe(0)
  })
})

describe('replaceIssue', () => {
  it('replaces the listed Issue of the same URL in its repository', () => {
    const v = view([repo('a/x', [issue('u1', ['scope']), issue('u2', ['scope'])]), repo('a/y', [issue('u3', [])])])
    const next = replaceIssue(v, 'A/X', issue('u2', ['scope', 'pause']))
    expect(next.repos![0].issues!.map((i) => i.pause)).toEqual([false, true])
    expect(next.repos![1]).toBe(v.repos![1])
    expect(v.repos![0].issues![1].pause).toBe(false)
  })
  it('keeps the view when the Issue is not listed there', () => {
    const v = view([repo('a/x', [issue('u1', [])])])
    expect(replaceIssue(v, 'a/x', issue('u9', []))).toBe(v)
    expect(replaceIssue(v, 'a/y', issue('u1', []))).toBe(v)
    const empty = view(null)
    expect(replaceIssue(empty, 'a/x', issue('u1', []))).toBe(empty)
  })
})

const run = (conclusion: string | null): Run => ({
  repo: 'a/x',
  name: 'n',
  workflow: 'w',
  status: conclusion === null ? 'in_progress' : 'completed',
  conclusion,
  createdAt: '2026-11-02T00:00:00Z',
  url: 'https://x/run',
})

describe('stageCounts', () => {
  it('counts the listed Issues by stage from labels, other stages as other', () => {
    const v = view([
      repo('a/x', [issue('u1', ['scope']), issue('u2', ['scope', 'shaped']), issue('u3', ['scope', 'shaped', 'delivered'])]),
      repo('a/y', [issue('u4', []), issue('u5', ['scope', 'shaped', 'pause'])]),
      repo('a/z', null),
    ])
    expect(stageCounts(v)).toEqual({ total: 5, shape: 1, deliver: 2, other: 2 })
  })
  it('counts zero Issues', () => {
    expect(stageCounts(view(null))).toEqual({ total: 0, shape: 0, deliver: 0, other: 0 })
    expect(stageCounts(view([]))).toEqual({ total: 0, shape: 0, deliver: 0, other: 0 })
  })
})

describe('needsYou', () => {
  it('is pending; pause alone is paused, and no Issue is both', () => {
    const groups = (labels: string[]) => [needsYou(issue('u', labels)), isPaused(issue('u', labels))]
    expect(groups(['pause'])).toEqual([false, true])
    expect(groups(['pending'])).toEqual([true, false])
    expect(groups(['pending', 'pause'])).toEqual([true, false])
    expect(groups(['scope'])).toEqual([false, false])
    const v = view([repo('a/x', [issue('u1', ['pause']), issue('u2', ['scope'])]), repo('a/y', [issue('u3', ['pending', 'pause'])])])
    expect([needsYouCount(v), pausedCount(v)]).toEqual([1, 1])
  })

  const withRepair = (u: string, labels: string[], state: RepairState) => ({ ...issue(u, labels), repair: { state, reason: 'r' } })
  it('leaves out a pending Issue Nibfin is repairing, and keeps the other states and an unread one', () => {
    expect(needsYou(withRepair('u', ['pending'], 'repairing'))).toBe(false)
    expect(needsYou(withRepair('u', ['pending'], 'choose'))).toBe(true)
    expect(needsYou(withRepair('u', ['pending'], 'act'))).toBe(true)
    // Not read yet, or the read failed: it still counts.
    expect(needsYou(issue('u', ['pending']))).toBe(true)
    // While Nibfin repairs it, a paused Issue waits for no answer: it is paused.
    expect(needsYou(withRepair('u', ['pending', 'pause'], 'repairing'))).toBe(false)
    expect(isPaused(withRepair('u', ['pending', 'pause'], 'repairing'))).toBe(true)
    expect(isPaused(withRepair('u', ['pending', 'pause'], 'choose'))).toBe(false)
    expect(repairing(withRepair('u', ['pending'], 'repairing'))).toBe(true)
    expect(repairing(withRepair('u', ['scope'], 'repairing'))).toBe(false)
  })
  it('counts and filters the same set, and counts the repairing ones it leaves out', () => {
    const v = view([
      repo('a/x', [
        withRepair('u1', ['pending'], 'repairing'),
        withRepair('u2', ['pending'], 'choose'),
        withRepair('u3', ['pending'], 'act'),
        issue('u4', ['pending']),
        withRepair('u5', ['pending', 'pause'], 'repairing'),
      ]),
      repo('a/y', [withRepair('u6', ['pending'], 'repairing')]),
    ])
    expect([needsYouCount(v), pausedCount(v), repairingCount(v)]).toEqual([3, 1, 2])
    const f = filterIssues(v, 'waiting')
    expect(f.repos!.map((r) => r.repo)).toEqual(['a/x'])
    expect(f.repos![0].issues!.map((i) => i.url)).toEqual(['u2', 'u3', 'u4'])
    expect(filterIssues(v, 'paused').repos!.flatMap((r) => r.issues!.map((i) => i.url))).toEqual(['u5'])
  })
})

describe('runCounts', () => {
  it('groups the conclusions of every listed Issue', () => {
    const v = view([
      repo('a/x', [
        { ...issue('u1', []), runs: [run('success'), run('failure'), run(null)] },
        { ...issue('u2', []), runs: [run('timed_out'), run('startup_failure'), run('cancelled'), run('success')] },
      ]),
    ])
    expect(runCounts(v)).toEqual({ total: 7, succeeded: 2, failed: 3, running: 1, skipped: 1, incomplete: false })
  })
  it('never counts a job stopped by its closed Issue as failed', () => {
    const done = (result: string) => ({ stage: 'deliver', state: 'done' as const, result })
    const v = view([repo('a/x', [{ ...issue('u1', []), runs: [], jobs: [done('ISSUE_CLOSED'), done('JOB_FAILED')] }])])
    expect(runCounts(v)).toMatchObject({ total: 2, failed: 1, skipped: 1 })
  })
  it('marks missing, failed and truncated run reads as incomplete', () => {
    const read = { ...issue('u1', []), runs: [run('success')] }
    expect(runCounts(view([repo('a/x', [read])])).incomplete).toBe(false)
    expect(runCounts(view([repo('a/x', [read, issue('u2', [])])])).incomplete).toBe(true)
    expect(runCounts(view([repo('a/x', [{ ...issue('u2', []), runs: null }])])).incomplete).toBe(true)
    expect(runCounts(view([repo('a/x', [{ ...read, runsError: err }])])).incomplete).toBe(true)
    const cut = runCounts(view([repo('a/x', [{ ...read, runsTruncated: true }])]))
    expect(cut).toMatchObject({ total: 1, succeeded: 1, incomplete: true })
  })
  it('counts no runs', () => {
    expect(runCounts(view(null))).toEqual({ total: 0, succeeded: 0, failed: 0, running: 0, skipped: 0, incomplete: false })
  })
})

describe('filterIssues', () => {
  const v = view([
    repo('a/x', [issue('u1', ['pause']), issue('u2', ['scope'])]),
    repo('a/y', [issue('u3', ['scope'])]),
    repo('a/z', null),
    repo('a/w', [issue('u4', ['pending'])]),
  ])
  const kept = (f: ReturnType<typeof filterIssues>) => f.repos!.map((r) => [r.repo, r.issues!.map((i) => i.url)])
  it('keeps the Issues of one group and drops empty repositories', () => {
    expect(kept(filterIssues(v, 'waiting'))).toEqual([['a/w', ['u4']]])
    expect(kept(filterIssues(v, 'paused'))).toEqual([['a/x', ['u1']]])
    expect(v.repos![0].issues).toHaveLength(2)
    expect(filterIssues(view(null), 'paused').repos).toEqual([])
  })
})
