// The Home hero's links to the public listings, on the web page (the route
// middleware) and in llms-full.txt. Astro's content modules are replaced, so
// these run without a build.

import { describe, expect, it, vi } from 'vitest'

import { marketplaceUrl, pluginDirectoryUrl } from '@/app/lib/store-links'

import { onRequest } from '@/app/hero-links'
import { GET } from '@/app/pages/llms-full.txt'

const own = { text: 'Quick start', link: 'quick-start/' }
const url = (id: string) => `https://site.test/${id === 'index' ? '' : `${id}/`}`

vi.mock('astro:content', () => ({ render: async () => ({ Content: null }) }))
vi.mock('@/app/llms/render', () => ({ createPageRenderer: async () => async () => '<p>Body.</p>' }))
vi.mock('@/app/llms/pages', () => ({
  docsPages: async () =>
    ['index', 'other'].map((id) => ({
      title: id,
      description: 'A page.',
      url: url(id),
      entry: { id, data: { title: id, hero: { actions: [own] } } },
    })),
}))

async function actionsOn(id: string) {
  const actions = [own]
  const context = { locals: { starlightRoute: { id, entry: { data: { hero: { actions } } } } } }
  await onRequest(context as never, async () => {})
  return actions.map((a) => a.link)
}

describe('Home hero listing links', () => {
  it('follow the hero buttons on the Home page only', async () => {
    expect(await actionsOn('')).toEqual([own.link, pluginDirectoryUrl, marketplaceUrl])
    expect(await actionsOn('quick-start')).toEqual([own.link])
    expect(await actionsOn('404')).toEqual([own.link])
  })

  it('are in the Home hero of llms-full.txt and no other', async () => {
    const [home, other] = (await (await GET({ locals: {} } as never)).text()).split(`<!-- page: ${url('other')} -->`)
    for (const link of [pluginDirectoryUrl, marketplaceUrl]) {
      expect(home).toContain(link)
      expect(other).not.toContain(link)
    }
  })
})
