import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { GetStartedFlow, OrganizationFlow } from './GetStartedFlow'

const text = (s: string) => s.replaceAll('<!-- -->', '').replace(/<[^>]+>/g, '')
const listOf = (html: string) =>
  [...html.match(/<ol class="sr-only">(.*?)<\/ol>/)![1].matchAll(/<li>(.*?)<\/li>/g)].map((m) => text(m[1]).split(':')[0])

describe('GetStartedFlow', () => {
  const html = renderToStaticMarkup(<GetStartedFlow />)

  it('is a diagram figure', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
    expect(html).toContain('data-diagram="get-started"')
  })

  it('lists the seven steps in order', () => {
    expect(listOf(html)).toEqual([
      '1. Install gh nibfin',
      '2. Install the Nibfin App',
      '3. Add a station',
      '4. Log in',
      '5. Prepare the repository',
      '6. Collaborators only',
      '7. Run the first Issue',
    ])
  })
})

describe('OrganizationFlow', () => {
  const html = renderToStaticMarkup(<OrganizationFlow />)

  it('is a diagram figure', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
    expect(html).toContain('data-diagram="organization"')
  })

  it('lists the three steps in order', () => {
    expect(listOf(html)).toEqual(['An admin installs the App', 'Each member adds a station', 'Each member runs init'])
  })
})
