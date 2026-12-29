import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { text } from '@/lib/testing'

import { GrowHelperFlow } from './GrowHelperFlow'
import { growHelperFlowText } from './GrowHelperFlow.text'

describe('GrowHelperFlow', () => {
  const html = renderToStaticMarkup(<GrowHelperFlow />)
  const items = [...html.match(/<ol class="sr-only">(.*?)<\/ol>/)![1].matchAll(/<li>(.*?)<\/li>/g)].map((m) => text(m[1]))

  it('is a diagram figure', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
    expect(html).toContain('data-diagram="grow-helper"')
  })

  it('lists the eight steps in order', () => {
    expect(items.map((item) => item.split(':')[0])).toEqual([
      'Create a repository',
      'Add the Nibfin connector',
      'Install the Nibfin App',
      'Prepare the repository',
      'Add a station',
      'Collaborators only',
      'Write a Proposal',
      'Plan and publish',
    ])
  })

  it('says the Proposal can be written later', () => {
    expect(items[6]).toContain('now or later')
    for (const output of [text(html), growHelperFlowText()]) {
      expect(output).toContain('now or later')
      expect(output).toContain('You can write the Proposal later')
    }
  })

  it('marks who does each step', () => {
    // The marks only: the details name Claude too.
    const marks = items.map((item) => item.match(/Who does it: ([^.]*)\./)![1].split('; '))
    expect(marks).toEqual([
      ['Claude Code plugin'],
      ['Only you'],
      ['Claude', 'Only you'],
      ['Claude'],
      ['Only you'],
      ['Only you'],
      ['Claude', 'Claude Code plugin'],
      ['Claude'],
    ])
    expect(items[0]).toContain('you on GitHub, or Claude Code with the plugin')
  })
})
