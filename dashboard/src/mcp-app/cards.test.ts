import { describe, expect, it } from 'vitest'

import type { Repair, StatusIssue } from '@/lib/status'

import { canAnswer, cardCall, cardData, maxRows } from './cards'

const url = (n: number, repo = 'o/r') => `https://github.com/${repo}/issues/${n}`
const issue = (n: number, over: Partial<StatusIssue> = {}): StatusIssue => ({
  number: n,
  title: `Issue ${n}`,
  url: url(n),
  labels: ['scope'],
  pause: false,
  pending: false,
  createdAt: '2026-11-01T00:00:00Z',
  jobs: [],
  blockedBy: [],
  ...over,
})
const repair = (state: Repair['state']): Repair => ({ state, reason: 'why', options: [{ number: 1, title: 'a', consequence: '', issueChange: '', recommended: true }] })
const summary = (over: object = {}) => ({ open: 9, stages: { shape: 2, deliver: 3, done: 1 }, ...over })

describe('cardCall', () => {
  it('keeps a view tool with its arguments and reads yourself otherwise', () => {
    expect(cardCall({ tool: 'view_repo', args: { repo: 'o/r' } })).toEqual({ tool: 'view_repo', args: { repo: 'o/r' } })
    expect(cardCall({ tool: 'view_hosts', args: {} })).toEqual({ tool: 'view_hosts', args: {} })
    expect(cardCall({ tool: 'view_delivered', args: { from: '2026-12-01' } })).toEqual({ tool: 'view_delivered', args: { from: '2026-12-01' } })
    expect(cardCall({ tool: 'init', args: { repo: 'o/r' } })).toEqual({ tool: 'view_person', args: {} })
    expect(cardCall(undefined)).toEqual({ tool: 'view_person', args: {} })
  })

  it('leaves out the translation, which the view keeps and never sends back', () => {
    const args = { repo: 'o/r', labels: { 'app.refresh': 'Aktualisieren' } }
    expect(cardCall({ tool: 'view_repo', args })).toEqual({ tool: 'view_repo', args: { repo: 'o/r' } })
    // The opening arguments themselves are not changed.
    expect(args.labels).toBeDefined()
  })
})

describe('the person card', () => {
  const result = {
    user: 'me',
    truncated: false,
    repos: [
      {
        repo: 'o/r',
        permission: 'WRITE',
        issues: [
          issue(1, { pause: true }),
          issue(2, { pending: true, repair: repair('act') }),
          issue(3, { pending: true, repair: repair('choose') }),
          issue(4, { pending: true, repair: repair('repairing') }),
          issue(5),
          issue(6),
          issue(7, { pending: true }),
        ],
      },
      { repo: 'o/a', permission: 'READ', issues: [issue(8, { url: url(8, 'o/a'), pending: true, repair: repair('choose') })] },
    ],
    liveJobs: [
      { repo: 'O/R', issue: 6, stage: 'deliver', state: 'queued', waiting: 'NO_HOST' },
      { repo: 'o/r', issue: 6, stage: 'shape', state: 'running', host: 'h' },
    ],
    summary: summary({
      stations: { busy: 1, total: 4 },
      issues: [
        { repo: 'O/R', number: 4, latestRun: 'failed' },
        { repo: 'o/r', number: 5, latestRun: 'failed', blockedByComplete: false },
        // A queued job is not a failure.
        { repo: 'o/r', number: 6, latestRun: 'none' },
      ],
    }),
  }
  const card = cardData('view_person', result, {})

  it('gives the numbers the summary returns and derives no queue number', () => {
    expect(card.scope).toEqual({ kind: 'person', user: 'me' })
    expect(card.stages).toEqual({ open: 9, shape: 2, deliver: 3, done: 1, other: 3 })
    expect(card.stations).toEqual({ busy: 1, total: 4 })
    expect(card.queued).toBeUndefined()
  })

  it('lists what needs you in a fixed order: not the repaired Issue, not the queued one', () => {
    expect(card.needs.map((i) => [i.repo, i.issue.number, i.need])).toEqual([
      ['o/a', 8, 'choose'],
      ['o/r', 3, 'choose'],
      ['o/r', 2, 'pending'],
      ['o/r', 7, 'pending'],
      ['o/r', 5, 'failed'],
    ])
    expect(card.paused.map((i) => [i.issue.number, i.need])).toEqual([[1, 'paused']])
    expect(card.needs.length + card.paused.length).toBeGreaterThan(maxRows)
    expect(card.issues).toHaveLength(8)
  })

  it('does not need you for a newest Job stopped by its closed Issue', () => {
    const c = cardData(
      'view_person',
      { repos: [{ repo: 'o/r', permission: 'WRITE', issues: [issue(1), issue(2, { pause: true })] }], summary: summary({ issues: [{ repo: 'o/r', number: 1, latestRun: 'stopped' }, { repo: 'o/r', number: 2, latestRun: 'stopped' }] }) },
      {},
    )
    expect(c.needs).toEqual([])
    expect(c.paused.map((i) => [i.issue.number, i.need])).toEqual([[2, 'paused']])
    expect([c.complete, c.notes]).toEqual([true, []])
  })

  it('lists each Issue once, by pause, pending, repair and newest Job', () => {
    const rows: [Partial<StatusIssue>, string, string | undefined][] = [
      [{ pause: true }, 'succeeded', 'paused'],
      [{ pause: true }, 'failed', 'paused'],
      [{ pending: true }, 'succeeded', 'pending'],
      [{ pause: true, pending: true, repair: repair('choose') }, 'failed', 'choose'],
      [{ pause: true, pending: true, repair: repair('act') }, 'succeeded', 'pending'],
      [{ pause: true, pending: true, repair: repair('repairing') }, 'failed', 'paused'],
      [{ pending: true, repair: repair('repairing') }, 'failed', undefined],
      [{}, 'failed', 'failed'],
    ]
    const c = cardData(
      'view_person',
      {
        repos: [{ repo: 'o/r', permission: 'WRITE', issues: rows.map(([over], n) => issue(n, over)) }],
        summary: summary({ issues: rows.map(([, latestRun], number) => ({ repo: 'o/r', number, latestRun })) }),
      },
      {},
    )
    expect(c.issues.map((i) => i.need)).toEqual(rows.map(([, , need]) => need))
    const numbers = (of: typeof c.needs) => of.map((i) => i.issue.number).sort()
    expect(numbers(c.needs)).toEqual([2, 3, 4, 7])
    expect(numbers(c.paused)).toEqual([0, 1, 5])
  })

  it('keeps the live jobs apart, running first, and sets who may answer', () => {
    const six = card.issues.find((i) => i.issue.number === 6)!
    expect(six.issue.jobs).toEqual([])
    expect(six.live.map((j) => j.state)).toEqual(['running', 'queued'])
    expect(card.issues.find((i) => i.issue.number === 3)!.issue.repair?.canAnswer).toBe(true)
    expect(card.issues.find((i) => i.issue.number === 8)!.issue.repair?.canAnswer).toBe(false)
    expect(card.issues.find((i) => i.issue.number === 5)!.blockersComplete).toBe(false)
    expect(card.complete).toBe(true)
  })

  it('names what was not read and never reports an unread number as zero', () => {
    const c = cardData(
      'view_person',
      {
        truncated: true,
        issuesError: { code: 'E', message: 'm' },
        repos: [
          { repo: 'o/x', permission: null, issues: null },
          { repo: 'o/r', permission: 'WRITE', issues: [issue(1, { pending: true, pendingCommentError: { code: 'C', message: 'n' } }), issue(2)] },
        ],
        summary: { stations: null, issues: [{ repo: 'o/r', number: 2, latestRun: null }] },
      },
      {},
    )
    expect([c.stages, c.stations, c.queued]).toEqual([undefined, undefined, undefined])
    expect(c.complete).toBe(false)
    expect(c.notes.join('\n')).toMatch(/E: m/)
    expect(c.notes.join('\n')).toMatch(/not every Issue/)
    expect(c.notes.join('\n')).toMatch(/o\/x were not read/)
    expect(c.notes.join('\n')).toMatch(/failed Job may be missing/)
    expect(c.notes.join('\n')).toMatch(/C: n/)
  })
})

describe('canAnswer', () => {
  it('needs write or higher', () => {
    for (const p of ['WRITE', 'MAINTAIN', 'ADMIN']) expect(canAnswer(p), p).toBe(true)
    for (const p of ['READ', 'TRIAGE', 'MODERATE', 'OTHER', null, undefined]) expect(canAnswer(p), String(p)).toBe(false)
  })
})

describe('the repository card', () => {
  const queue = { queued: 2, running: 1, hostsOnline: 1, hostsTotal: 1, shared: { busy: 1, total: 3 } }

  it('takes its scope, queue and station numbers from the result', () => {
    const c = cardData(
      'view_repo',
      { repo: 'o/r', issues: [issue(1, { pause: true })], permission: 'ADMIN', summary: summary(), health: { worker: { answered: true, queue } } },
      { repo: 'github.com/o/r' },
    )
    expect(c.scope).toEqual({ kind: 'repo', repo: 'o/r' })
    expect([c.stations, c.queued]).toEqual([{ busy: 1, total: 3 }, 2])
    expect([c.needs, c.paused.map((i) => i.need)]).toEqual([[], ['paused']])
  })

  it('labels a queue, a last Job and Issues that were not read', () => {
    const c = cardData(
      'view_repo',
      {
        issues: null,
        issuesError: { code: 'I', message: 'no issues' },
        lastJobError: { code: 'L', message: 'no job' },
        health: { worker: { answered: false, error: { code: 'W', message: 'down' } } },
      },
      { repo: 'github.com/o/r' },
    )
    expect(c.scope).toEqual({ kind: 'repo', repo: 'o/r' })
    expect([c.queued, c.stations, c.complete]).toEqual([undefined, undefined, false])
    expect(c.notes).toEqual(['The queue was not read: W: down', 'The last Job could not be read: L: no job', 'Issues could not be read: I: no issues'])
  })
})

describe('the stations card', () => {
  it('lists no Issues, only running then queued jobs', () => {
    const jobs = [
      { repo: 'o/r', issue: 1, stage: 'shape', state: 'queued' },
      { repo: 'o/r', issue: 2, stage: 'deliver', state: 'running' },
    ]
    const c = cardData('view_hosts', { owner: 'o', queue: { queued: 1, running: 1, shared: { busy: 1, total: 2 } }, jobs }, {})
    expect(c.scope).toEqual({ kind: 'hosts', owner: 'o' })
    expect([c.stations, c.queued, c.stages]).toEqual([{ busy: 1, total: 2 }, 1, undefined])
    expect(c.issues).toEqual([])
    expect(c.jobs?.map((j) => j.issue)).toEqual([2, 1])
    expect(c.notes).toEqual([])
  })

  it('gives the same card whatever Issue state the 24-hour records carry', () => {
    const result = { owner: 'o', queue: { queued: 0, running: 1 }, jobs: [{ repo: 'o/r', issue: 2, stage: 'deliver', state: 'running' }] }
    const record = { repo: 'o/r', issue: 3, stage: 'shape', result: 'ISSUE_CLOSED' }
    const records = [
      { ...record, issueState: { state: 'CLOSED', reason: 'NOT_PLANNED' } },
      { ...record, issueState: null },
      { ...record, aLaterField: 1 },
    ]
    expect(cardData('view_hosts', { ...result, records, summary: { issueClosed: 3 } }, {})).toEqual(cardData('view_hosts', result, {}))
  })

  it('says when the stations or their jobs were not read', () => {
    const failed = cardData('view_hosts', { statusError: { code: 'S', message: 'x' } }, { org: 'o' })
    expect(failed.scope).toEqual({ kind: 'hosts', owner: 'o' })
    expect([failed.jobs, failed.queued]).toEqual([undefined, undefined])
    expect(failed.notes).toEqual(['The stations could not be read: S: x'])
    expect(cardData('view_hosts', {}, {}).notes).toEqual(['The running and queued jobs were not read.'])
  })
})
