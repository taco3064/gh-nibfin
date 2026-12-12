import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { RepositoryFiles } from './RepositoryFiles'

const html = renderToStaticMarkup(<RepositoryFiles />)
const text = (s: string) => s.replaceAll('<!-- -->', '').replace(/<[^>]+>/g, '')
const items = [...html.match(/<ol class="sr-only">(.*?)<\/ol>/)![1].matchAll(/<li>(.*?)<\/li>/g)].map((m) => text(m[1]))

describe('RepositoryFiles', () => {
  it('is a diagram figure', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
  })

  it('lists the six nodes, starting with the settings file', () => {
    expect(items[0].split(':')[0]).toBe('.nibfin/settings.json')
    expect(items.map((item) => item.split(':')[0]).sort()).toEqual(
      ['.github/workflows/', '.nibfin/Containerfile', '.nibfin/settings.json', 'Default branch protection', 'Required reviews', 'Role skill files'].sort(),
    )
  })
})
