import { describe, expect, it } from 'vitest'

import { homeTitle } from '@/app/llms/site'

import { onRequest } from '@/app/search-titles'

const head = () => [
  { tag: 'title', attrs: {}, content: 'Tools | Nibfin' },
  { tag: 'meta', attrs: { property: 'og:title', content: 'Tools' } },
  { tag: 'meta', attrs: { property: 'og:type', content: 'article' } },
]

async function headOf(id: string, searchTitle?: string) {
  const route = { id, head: head(), entry: { data: { searchTitle } } }
  await onRequest({ locals: { starlightRoute: route } } as never, async () => {})
  return route.head
}

const titled = (title: string, shared: string, type: string) => [
  { tag: 'title', attrs: {}, content: title },
  { tag: 'meta', attrs: { property: 'og:title', content: shared } },
  { tag: 'meta', attrs: { property: 'og:type', content: type } },
  { tag: 'meta', attrs: { name: 'twitter:title', content: shared }, content: '' },
]

describe('search titles', () => {
  it('give the Home page one title and the website type', async () => {
    expect(await headOf('')).toEqual(titled(homeTitle, homeTitle, 'website'))
  })

  it('replace the title of a page with a search title, keeping the suffix', async () => {
    expect(await headOf('mcp/tools', 'MCP tools')).toEqual(titled('MCP tools | Nibfin', 'MCP tools', 'article'))
  })

  it.each(['mcp', '404'])('leave the page %s as it is', async (id) => {
    expect(await headOf(id)).toEqual(head())
  })
})
