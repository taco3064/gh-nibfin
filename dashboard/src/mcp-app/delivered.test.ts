import { describe, expect, it } from 'vitest'

import { zoneToday } from '@/app/lib/summary'

import { cardData } from './cards'
import { daySentence, deliveredCard, periodLabel } from './delivered'

const now = new Date('2026-12-10T20:00:00Z')

const date = (i: number) => `2026-12-${String(i + 1).padStart(2, '0')}`

const day = (d: string, repos: [string, number][], over: object = {}) => ({
  date: d,
  total: repos.reduce((n, [, c]) => n + c, 0),
  repos: repos.map(([repo, count]) => ({ repo, count })),
  complete: true,
  ...over,
})

const answer = (days: ReturnType<typeof day>[], over: object = {}) => {
  const repos = new Map<string, number>()
  for (const d of days) for (const r of d.repos) repos.set(r.repo, (repos.get(r.repo) ?? 0) + r.count)
  return {
    from: `${days[0]?.date}T00:00:00Z`,
    to: `${days.at(-1)?.date}T23:59:59Z`,
    time_zone: 'UTC',
    scope: {},
    total: days.reduce((n, d) => n + d.total, 0),
    repos: [...repos].sort().map(([repo, total]) => ({ repo, total })),
    days,
    complete: days.every((d) => d.complete),
    ...over,
  }
}

const week = answer([
  day(date(8), [['acme/app', 3], ['acme/api', 2]]),
  day(date(9), [['acme/api', 6]]),
])

describe('deliveredCard', () => {
  it('maps the per-day and per-repository counts and the legend totals', () => {
    const { delivered, notes, complete } = deliveredCard(week, {}, now)
    expect(delivered.total).toBe(11)
    expect(delivered.legend).toEqual([
      { color: 1, label: 'acme/api', total: 8 },
      { color: 2, label: 'acme/app', total: 3 },
    ])
    expect(delivered.days?.[0]).toMatchObject({
      total: 5,
      repos: [{ repo: 'acme/api', count: 2 }, { repo: 'acme/app', count: 3 }],
      segments: [{ key: '1', count: 2 }, { key: '2', count: 3 }],
      incomplete: false,
    })
    expect(delivered.scope).toBe('All your repositories')
    expect(periodLabel(delivered)).toBe('Wed 9 Dec – Thu 10 Dec')
    expect([notes, complete]).toEqual([[], true])
  })

  it('covers periods of 1 and 14 days', () => {
    const one = deliveredCard(answer([day(date(0), [['a/b', 1]])]), {}, now).delivered
    expect(one.days).toHaveLength(1)
    expect(periodLabel(one)).toBe('Tue 1 Dec')
    const two = deliveredCard(answer(Array.from({ length: 14 }, (_, i) => day(date(i), [['a/b', i]]))), {}, now).delivered
    expect(two.days?.map((d) => d.total)).toEqual(Array.from({ length: 14 }, (_, i) => i))
    expect(periodLabel(two)).toBe('Tue 1 Dec – Mon 14 Dec')
  })

  it('marks incomplete days and gives each reason once', () => {
    const why = { complete: false, incomplete: [{ code: 'RATE_LIMITED', message: 'GitHub rate limit' }] }
    const { delivered, notes, complete } = deliveredCard(answer([day(date(0), [], why), day(date(1), [], why), day(date(2), [])]), {}, now)
    expect(delivered.days?.map((d) => d.incomplete)).toEqual([true, true, false])
    expect(notes).toEqual(['RATE_LIMITED: GitHub rate limit'])
    expect(complete).toBe(false)
  })

  it('shows what it cannot read as not read, never as zero', () => {
    const none = deliveredCard({ total: '4', days: 'x' }, {}, now)
    expect(none.delivered).toMatchObject({ total: null, days: null, legend: [] })
    expect(none.notes).toEqual(['The delivered counts were not read.'])
    const part = deliveredCard({ total: null, days: [{ date: date(0), total: '3' }, { date: 7 }] }, {}, now)
    expect(part.delivered.days).toMatchObject([{ total: null, repos: [], incomplete: true }])
    expect(part.notes).toEqual(['Some days were not read.', 'The period total was not read.', 'The totals per repository were not read.'])
    expect(daySentence(part.delivered.days![0], false)).toBe('Tue 1 Dec: delivered count not read, not read completely')
  })

  it('shares the last color among the smallest of seven or more repositories, keeping every name', () => {
    const repos = Array.from({ length: 8 }, (_, i): [string, number] => [`acme/r${i}`, 10 - i])
    const { delivered } = deliveredCard(answer([day(date(0), repos)]), {}, now)
    expect(delivered.legend).toHaveLength(6)
    expect(delivered.legend.at(-1)).toEqual({ color: 6, label: '3 other repositories', total: 12 })
    expect(delivered.days![0].segments.at(-1)).toEqual({ key: '6', count: 12 })
    for (const [repo, count] of repos) expect(daySentence(delivered.days![0], false)).toContain(`${repo} ${count}`)
    expect(deliveredCard(answer([day(date(0), repos.slice(0, 6))]), {}, now).delivered.legend.map((r) => r.label)).toEqual(repos.slice(0, 6).map(([r]) => r))
  })

  it('marks today only when the period ends today in its zone', () => {
    const at = (zone: string, last: string) => deliveredCard(answer([day(last, [])], { time_zone: zone }), {}, now).delivered.today
    expect(at('UTC', date(9))).toBe(date(9))
    expect(at('Asia/Taipei', date(10))).toBe(date(10))
    expect(at('Asia/Taipei', date(9))).toBeUndefined()
    expect(at('Nowhere/Else', date(9))).toBeUndefined()
    expect(zoneToday('Nowhere/Else', now)).toBeUndefined()
  })

  it('names the scope, from the arguments when the result gives none', () => {
    const scope = (s: unknown, args = {}) => deliveredCard({ ...week, scope: s }, args, now).delivered.scope
    expect(scope({ repo: 'acme/app' })).toBe('acme/app')
    expect(scope({ project: 'p1' })).toBe('Project p1')
    expect(scope({ org: 'acme' })).toBe('acme')
    expect(scope(undefined, { repo: 'acme/api' })).toBe('acme/api')
  })

  it('reads a day aloud with its date, total and repositories', () => {
    const [first] = deliveredCard(week, {}, now).delivered.days!
    expect(daySentence(first, true)).toBe('Wed 9 Dec (today): 5 delivered (acme/api 2, acme/app 3)')
  })

  it('is what cardData gives for view_delivered', () => {
    const card = cardData('view_delivered', week, {})
    expect(card.scope).toEqual({ kind: 'delivered' })
    expect(card.delivered?.total).toBe(11)
    expect(card.issues).toEqual([])
  })
})
