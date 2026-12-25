import { describe, expect, it } from 'vitest'

import { ctfdCaseSummary, ctfdRepairCase } from './ctfd-repair-case'
import { caseTime } from './self-repair-case'

const at = ctfdRepairCase.map((s) => Date.parse(s.at))
const minutesSinceChange = (step: number) => Math.round((at[step] - at[0]) / 60000)

describe('ctfdRepairCase', () => {
  it('has six steps in time order, starting after midnight in Taipei', () => {
    expect(ctfdRepairCase).toHaveLength(6)
    expect(at).toEqual([...at].sort((a, b) => a - b))
    expect(caseTime(ctfdRepairCase[0].at)).toBe('25 Dec, 00:42')
  })

  it('links only to nfex-ctfd pages', () => {
    for (const l of ctfdRepairCase.flatMap((s) => s.links)) {
      expect(l.href).toMatch(/^https:\/\/github\.com\/taco3064\/nfex-ctfd\/(issues|pull|actions\/runs)\/\d+$/)
    }
  })

  it('states the times its steps show', () => {
    // The fix merge is the fifth step, verification the sixth.
    expect(ctfdCaseSummary).toContain(`merged ${minutesSinceChange(4)} minutes after`)
    expect(ctfdCaseSummary).toContain(`about ${minutesSinceChange(5)} minutes after`)
  })
})
