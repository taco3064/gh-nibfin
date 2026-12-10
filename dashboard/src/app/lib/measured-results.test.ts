import { describe, expect, it } from 'vitest'

import { before, figure, perThousandText, ratioText, withNibfin } from './measured-results'

describe('measured results', () => {
  it('prints the measured figures', () => {
    expect([before.mergedPullRequests, before.linesChanged, before.monthlyPlan].map(figure)).toEqual(['14', '22,000', '3,200'])
    expect([withNibfin.mergedPullRequests, withNibfin.linesChanged, withNibfin.monthlyPlan].map(figure)).toEqual(['275', '120,000', '6,300'])
  })

  it('derives the per-NT$1,000 values from them', () => {
    expect(perThousandText(before, 'mergedPullRequests')).toBe('4.4')
    expect(perThousandText(withNibfin, 'mergedPullRequests')).toBe('44')
    expect(perThousandText(before, 'linesChanged')).toBe('6,900')
    expect(perThousandText(withNibfin, 'linesChanged')).toBe('19,000')
  })

  it('derives the ratios from the same figures', () => {
    expect(ratioText('mergedPullRequests')).toBe('10')
    expect(ratioText('linesChanged')).toBe('2.8')
  })
})
