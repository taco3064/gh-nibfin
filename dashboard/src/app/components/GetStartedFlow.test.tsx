import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { text } from '@/lib/testing'

import { GetStartedFlow, OrganizationFlow } from './GetStartedFlow'

const listOf = (html: string) =>
  [...html.match(/<ol class="sr-only">(.*?)<\/ol>/)![1].matchAll(/<li>(.*?)<\/li>/g)].map((m) => text(m[1]).split(':')[0])

describe('GetStartedFlow', () => {
  const html = renderToStaticMarkup(<GetStartedFlow />)

  it('is a diagram figure', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
    expect(html).toContain('data-diagram="get-started"')
  })

  it('lists the five setup steps in order', () => {
    expect(listOf(html)).toEqual([
      '1. Add the Nibfin connector',
      '2. Install the Nibfin App',
      '3. Prepare the repository',
      '4. Add a station',
      '5. Collaborators only',
    ])
  })
})

describe('GetStartedFlow frequencies', () => {
  const html = renderToStaticMarkup(<GetStartedFlow />)
  const items = [...html.match(/<ol class="sr-only">(.*?)<\/ol>/)![1].matchAll(/<li>(.*?)<\/li>/g)].map((m) => text(m[1]))

  it('marks each step with how often it is done', () => {
    const marks = ['Once per person', 'Once per account or organization', 'Once per repository', 'Once per machine', 'Once per repository']
    marks.forEach((mark, i) => expect(items[i]).toContain(mark))
    expect(html).not.toContain('Run the first Issue')
  })

  it('says who does each step', () => {
    const actors = ['you, in Claude', 'Claude links; you install', 'Claude runs init; you confirm', 'you, in your own terminal', 'an admin, on GitHub']
    actors.forEach((actor, i) => expect(items[i]).toContain(actor))
  })
})

describe('OrganizationFlow', () => {
  const html = renderToStaticMarkup(<OrganizationFlow />)

  it('is a diagram figure', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
    expect(html).toContain('data-diagram="organization"')
  })

  it('lists the four steps in order', () => {
    expect(listOf(html)).toEqual([
      'An admin installs the App',
      'Each member adds the connector',
      'Each member has Claude run init',
      'Each member adds a station',
    ])
  })
})
