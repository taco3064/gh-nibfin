import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { selfRepairCase } from '@/app/lib/self-repair-case'

import { SelfRepairCase } from './SelfRepairCase'

const html = renderToStaticMarkup(<SelfRepairCase />)

describe('SelfRepairCase', () => {
  it('renders one list item per step', () => {
    expect(html).toContain('data-slot="self-repair-case"')
    expect(html.match(/<li /g)).toHaveLength(selfRepairCase.length)
  })

  it('links every step to its real page and states the elapsed time', () => {
    for (const l of selfRepairCase.flatMap((s) => s.links)) expect(html).toContain(`href="${l.href}"`)
    expect(html).toContain('1 h 38 min')
  })

  it('does not use a card', () => {
    expect(html).not.toContain('class="card')
  })
})
