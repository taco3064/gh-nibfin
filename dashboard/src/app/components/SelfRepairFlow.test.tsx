import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { text } from '@/lib/testing'

import { SelfRepairFlow } from './SelfRepairFlow'

const html = renderToStaticMarkup(<SelfRepairFlow />)
const items = [...html.match(/<ol class="sr-only">(.*)<\/ol>/)![1].matchAll(/<li>(.*?)<\/li>/g)].map((m) => text(m[1]))

describe('SelfRepairFlow', () => {
  it('is a diagram figure marked as an illustration', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
    expect(html).toContain('Illustration: an error fixes itself')
  })

  it('lists the six steps in order', () => {
    expect(items.map((item) => item.split(':')[0])).toEqual([
      'Error in the website',
      'Plus opens Website error',
      'Nibfin fixes',
      'Merged',
      'Deployed',
      'Error gone',
    ])
  })
})
