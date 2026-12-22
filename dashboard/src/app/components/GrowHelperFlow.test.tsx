import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { text } from '@/lib/testing'

import { GrowHelperFlow } from './GrowHelperFlow'

describe('GrowHelperFlow', () => {
  const html = renderToStaticMarkup(<GrowHelperFlow />)
  const items = [...html.match(/<ol class="sr-only">(.*?)<\/ol>/)![1].matchAll(/<li>(.*?)<\/li>/g)].map((m) => text(m[1]))

  it('is a diagram figure', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
    expect(html).toContain('data-diagram="grow-helper"')
  })

  it('lists the six steps in order', () => {
    expect(items.map((item) => item.split(':')[0])).toEqual([
      '1. Create a repository',
      '2. Add the Nibfin App',
      '3. Run init',
      '4. Write a Proposal',
      '5. Set up a station',
      '6. Plan and publish',
    ])
  })

  it('marks who does each step', () => {
    const marks = [['Your Claude Code', 'Only you'], ['Your Claude Code', 'Only you'], ['Your Claude Code'], ['Your Claude Code'], ['Only you'], ['Your Claude Code', 'Only you']]
    marks.forEach((names, i) => names.forEach((name) => expect(items[i]).toContain(name)))
    expect(items[2]).not.toContain('Only you')
    expect(items[4]).not.toContain('Your Claude Code')
  })
})
