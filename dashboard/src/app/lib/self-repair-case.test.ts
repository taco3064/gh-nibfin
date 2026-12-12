import { describe, expect, it } from 'vitest'

import { repairSpan, selfRepairCase } from './self-repair-case'

describe('selfRepairCase', () => {
  it('has seven steps in time order', () => {
    expect(selfRepairCase).toHaveLength(7)
    const times = selfRepairCase.map((s) => Date.parse(s.at))
    expect(times).toEqual([...times].sort((a, b) => a - b))
  })

  it('links only to Nibfin repository pages', () => {
    const links = selfRepairCase.flatMap((s) => s.links)
    expect(links.length).toBeGreaterThan(0)
    for (const l of links) expect(l.href).toMatch(/^https:\/\/github\.com\/taco3064\/gh-nibfin\/(issues|pull|actions\/runs)\/\d+$/)
  })
})

describe('repairSpan', () => {
  it('measures the failed run to the green run', () => {
    expect(repairSpan()).toBe('1 h 38 min')
  })

  it('writes minutes only under an hour', () => {
    const steps = [
      { at: '2026-01-01T00:00:00Z', title: 'Verification after the merge failed', links: [] },
      { at: '2026-01-01T00:20:00Z', title: 'Verified', links: [] },
    ]
    expect(repairSpan(steps)).toBe('20 min')
  })

  it('is empty when a step is missing', () => {
    expect(repairSpan([])).toBe('')
  })
})
