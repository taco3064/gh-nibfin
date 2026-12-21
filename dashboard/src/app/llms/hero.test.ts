// The hero of each page in llms-full.txt, which holds what the page's
// frontmatter does and nothing added to it. Astro's content modules are
// replaced, so this runs without a build.

import { describe, expect, it, vi } from 'vitest'

import { GET } from '@/app/pages/llms-full.txt'

const url = (id: string) => `https://site.test/${id === 'index' ? '' : `${id}/`}`

vi.mock('astro:content', () => ({ render: async () => ({ Content: null }) }))
vi.mock('@/app/llms/render', () => ({ createPageRenderer: async () => async () => '<p>Body.</p>' }))
vi.mock('@/app/llms/pages', () => ({
  docsPages: async () =>
    ['index', 'other'].map((id) => ({
      title: id,
      description: 'A page.',
      url: url(id),
      entry: { id, data: { title: id, ...(id === 'index' && { hero: { actions: [{ text: 'Quick start', link: 'quick-start/' }] } }) } },
    })),
}))

describe('page heroes in llms-full.txt', () => {
  it('holds the frontmatter buttons of a page with a hero, and no hero elsewhere', async () => {
    const [home, other] = (await (await GET({ locals: {} } as never)).text()).split(`<!-- page: ${url('other')} -->`)
    expect(home!.match(/\]\(/g)).toHaveLength(1)
    expect(home).toContain('[Quick start](https://site.test/quick-start/)')
    expect(other).not.toContain('Quick start')
  })
})
