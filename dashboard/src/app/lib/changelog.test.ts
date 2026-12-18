import { describe, expect, it } from 'vitest'

import { groupWeeks, verificationUrl, weekStarts, type ClosedIssue } from './changelog'

const closed = (number: number, closedAt: string, repo = 'taco3064/gh-nibfin'): ClosedIssue => ({ repo, number, title: `#${number}`, url: 'u', closedAt })

describe('changelog weeks', () => {
  // 2026-12-14 is a Monday; Taipei's Monday starts at 16:00 UTC on Sunday.
  it('starts a week on Monday 00:00 in Taipei', () => {
    expect(new Date(weekStarts(new Date('2026-12-13T15:59:59Z'))[0]).toISOString()).toBe('2026-12-06T16:00:00.000Z')
    expect(new Date(weekStarts(new Date('2026-12-13T16:00:00Z'))[0]).toISOString()).toBe('2026-12-13T16:00:00.000Z')
    expect(weekStarts(new Date('2026-12-18T00:00:00Z'))).toHaveLength(8)
  })

  it('puts each Issue in the week it closed, with every repository counted', () => {
    const weeks = groupWeeks(new Date('2026-12-18T00:00:00Z'), [
      closed(1, '2026-12-13T16:00:00Z'),
      closed(2, '2026-12-13T15:59:59Z'),
      closed(3, '2026-10-25T16:00:00Z'),
      closed(4, '2026-10-25T15:59:59Z'),
    ])
    expect(weeks).toHaveLength(8)
    expect([weeks[0].start, weeks[0].end]).toEqual(['2026-12-14', '2026-12-20'])
    expect(weeks[7].start).toBe('2026-10-26')
    expect(weeks.map((w) => w.repos.flatMap((r) => r.issues.map((i) => i.number)))).toEqual([[1], [2], [], [], [], [], [], [3]])
    expect(weeks[3].repos.map((r) => [r.repo, r.issues.length])).toEqual([
      ['taco3064/nibfin-core', 0],
      ['taco3064/gh-nibfin', 0],
      ['taco3064/nibfin-e2e', 0],
      ['taco3064/nibfin-plugin', 0],
    ])
  })
})

describe('verification link', () => {
  const run = 'https://github.com/taco3064/nibfin-e2e/actions/runs/123'

  it('is the first run URL, without the punctuation after it', () => {
    expect(verificationUrl(`Verified by ${run}. Also https://github.com/taco3064/nibfin-e2e/actions/runs/456`)).toBe(run)
    expect(verificationUrl(`(${run}/job/9)`)).toBe(run)
  })

  it('is absent without a nibfin-e2e run URL', () => {
    expect(verificationUrl('https://github.com/taco3064/gh-nibfin/actions/runs/1')).toBeUndefined()
    expect(verificationUrl('')).toBeUndefined()
  })
})
