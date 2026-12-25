import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { ctfdCaseSummary, ctfdRepairCase } from '@/app/lib/ctfd-repair-case'
import { caseSummary, selfRepairCase } from '@/app/lib/self-repair-case'

import { SelfRepairCase } from './SelfRepairCase'
import { selfRepairCaseText } from './SelfRepairCase.text'

const cases = [
  { name: "Nibfin's own case", steps: selfRepairCase, summary: caseSummary(), elapsed: '1 h 38 min' },
  { name: 'the nfex-ctfd case', steps: ctfdRepairCase, summary: ctfdCaseSummary, elapsed: '75 minutes' },
]

describe.each(cases)('SelfRepairCase with $name', ({ steps, summary, elapsed }) => {
  const html = renderToStaticMarkup(<SelfRepairCase steps={steps} summary={summary} />)
  const text = selfRepairCaseText({ steps, summary })

  it('renders one list item per step', () => {
    expect(html).toContain('data-slot="self-repair-case"')
    expect(html.match(/<li /g)).toHaveLength(steps.length)
    expect(text.match(/^\d+\. /gm)).toHaveLength(steps.length)
  })

  it('links every step to its real page and states the elapsed time', () => {
    for (const l of steps.flatMap((s) => s.links)) {
      expect(html).toContain(`href="${l.href}"`)
      expect(text).toContain(`(${l.href})`)
    }
    expect(html).toContain(elapsed)
    expect(text).toContain(elapsed)
  })

  it('does not use a card', () => {
    expect(html).not.toContain('class="card')
  })
})
