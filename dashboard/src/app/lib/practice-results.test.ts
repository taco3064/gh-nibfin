import { describe, expect, it } from 'vitest'

import { showcaseStart } from './summary'
import { breakRate, percentText, practiceCounts } from './practice-results'

describe('breakRate', () => {
  it('divides the self-found failures by the delivered Issues', () => {
    expect(breakRate(5, 50)).toBe(0.1)
    expect(breakRate(0, 50)).toBe(0)
  })

  it('is unknown when a count is unknown or nothing was delivered', () => {
    expect(breakRate(null, 50)).toBeNull()
    expect(breakRate(5, null)).toBeNull()
    expect(breakRate(undefined, 50)).toBeNull()
    expect(breakRate(5, 0)).toBeNull()
  })
})

describe('percentText', () => {
  it('uses one decimal under 10% and whole numbers above', () => {
    expect(percentText(5 / 57)).toBe('8.8%')
    expect(percentText(0)).toBe('0.0%')
    expect(percentText(0.123)).toBe('12%')
  })

  it('shows a dash for an unknown rate', () => {
    expect(percentText(null)).toBe('—')
  })
})

describe('practiceCounts', () => {
  const base = { since: showcaseStart, created: 10, delivered: 8 }

  it('keeps the counts the Worker sent', () => {
    expect(practiceCounts({ ...base, failures: 2, duplicates: 1, stuck: 0 })).toEqual({ delivered: 8, failures: 2, duplicates: 1, stuck: 0 })
  })

  it('maps absent and unread fields to null, not 0', () => {
    expect(practiceCounts(base)).toEqual({ delivered: 8, failures: null, duplicates: null, stuck: null })
    expect(practiceCounts(undefined).delivered).toBeNull()
    expect(practiceCounts({ ...base, failures: null }).failures).toBeNull()
  })

  it('never lets duplicates change the rate', () => {
    const a = practiceCounts({ ...base, failures: 2, duplicates: 0 })
    const b = practiceCounts({ ...base, failures: 2, duplicates: 9 })
    expect(breakRate(a.failures, a.delivered)).toBe(breakRate(b.failures, b.delivered))
  })
})
