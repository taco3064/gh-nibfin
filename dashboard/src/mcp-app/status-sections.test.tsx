import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import type { StatusIssue } from '@/lib/status'
import { text } from '@/lib/testing'

import { cardData } from './cards'
import { StatusCard } from './status-card'

const issue = (number: number, over: Partial<StatusIssue> = {}): StatusIssue => ({
  number,
  title: `Issue ${number}`,
  url: `https://github.com/o/r/issues/${number}`,
  labels: ['scope'],
  pause: false,
  pending: false,
  createdAt: '2026-11-01T00:00:00Z',
  jobs: [],
  blockedBy: [],
  ...over,
})
const waiting = (n: number) => issue(n, { pending: true })
const paused = (n: number) => issue(n, { pause: true })

function render(issues: StatusIssue[], over: object = {}) {
  const data = cardData('view_person', { repos: [{ repo: 'o/r', permission: 'WRITE', issues }], truncated: false, ...over }, {})
  const html = renderToStaticMarkup(<StatusCard data={data} onOpen={() => {}} />)
  return {
    html,
    text: text(html),
    rows: [...html.matchAll(/data-open-issue="[^"]*\/(\d+)"/g)].map((m) => Number(m[1])),
  }
}

describe('the two sections of the status card', () => {
  it('lists five Issues over both, those that need you first, and counts the rest of each', () => {
    const c = render([paused(1), paused(2), paused(3), waiting(4), waiting(5), waiting(6)])
    expect(c.rows).toEqual([4, 5, 6, 1, 2])
    expect(c.text).toContain('Needs you (3)')
    expect(c.text).toContain('Paused (3)')
    expect(c.text.indexOf('Needs you (3)')).toBeLessThan(c.text.indexOf('Paused (3)'))
    expect(c.text.match(/more\. Ask/g)).toHaveLength(1)
    expect(c.text).toContain('1 more.')
  })

  it('keeps the heading and count of the paused ones when no row is left, without a list', () => {
    const c = render([1, 2, 3, 4, 5, 6].map(waiting).concat(paused(7), paused(8)))
    expect(c.rows).toEqual([1, 2, 3, 4, 5])
    const section = c.html.slice(c.html.indexOf('data-slot="paused"'))
    expect(text(section)).toContain('Paused (2)')
    expect(text(section)).toContain('2 more.')
    expect(section).not.toContain('<ul')
  })

  it('leaves out a section without Issues', () => {
    const c = render([waiting(1)])
    expect(c.html).toContain('data-slot="needs"')
    expect(c.html).not.toContain('data-slot="paused"')
  })

  it.each([
    ['says that no Issue needs you', {}, 'No Issue needs you.'],
    ['says less after an incomplete read', { truncated: true }, 'No Issue that was read needs you.'],
    ['says neither above manual Issues', { manualIssues: [{ repo: 'o/r', number: 9, title: 'm', url: 'https://github.com/o/r/issues/9', openBlockers: 0, blocking: 0, ready: true }] }, undefined],
  ])('with only paused Issues %s', (_, over, sentence) => {
    const c = render([paused(1)], over)
    expect(c.rows).toEqual([1])
    expect(c.html).not.toContain('data-slot="needs"')
    expect(c.text).toContain('Paused (1)')
    if (sentence) expect(c.text.indexOf(sentence)).toBeGreaterThan(-1)
    else expect(c.text).not.toContain('needs you.')
  })
})
