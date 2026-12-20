import { afterEach, describe, expect, it, vi } from 'vitest'

import { breadcrumbTrail, onRequest } from '@/app/breadcrumbs'

const link = (label: string, current: string) =>
  ({ type: 'link' as const, label, href: `/base/${label}/`, isCurrent: label === current, badge: undefined, attrs: {} })
const group = (label: string, entries: ReturnType<typeof link>[]) =>
  ({ type: 'group' as const, label, entries, collapsed: true, badge: undefined })

const names = (current: string) => breadcrumbTrail([
  link('Overview', current),
  group('Claude', [link('Claude', current), link('Connect', current)]),
  group('Reference', [link('CLI', current), link('FAQ', current)]),
]).map((c) => c.name)

describe('breadcrumbTrail', () => {
  it.each([
    ['Connect', ['Claude', 'Connect']],
    ['Claude', ['Claude']],
    ['FAQ', ['FAQ']],
    ['CLI', ['CLI']],
    ['404', []],
  ])('leads to %s', (current, trail) => {
    expect(names(current)).toEqual(trail)
  })
})

describe('breadcrumbs middleware', () => {
  afterEach(() => vi.unstubAllEnvs())

  async function headOf(id: string, current: string) {
    vi.stubEnv('SITE', 'https://site.test')
    vi.stubEnv('BASE_URL', '/base/')
    const sidebar = [group('Claude', [link('Claude', current), link('Connect', current)])]
    const route = { id, sidebar, head: [] as { content: string }[] }
    await onRequest({ locals: { starlightRoute: route } } as never, async () => {})
    return route.head.map((t) => JSON.parse(t.content))
  }

  const item = (position: number, name: string, path: string) =>
    ({ '@type': 'ListItem', position, name, item: `https://site.test/base/${path}` })

  it('adds the trail from Home with absolute URLs', async () => {
    expect(await headOf('mcp/connect', 'Connect')).toEqual([{
      '@context': 'https://schema.org',
      '@type': 'BreadcrumbList',
      itemListElement: [item(1, 'Nibfin', ''), item(2, 'Claude', 'Claude/'), item(3, 'Connect', 'Connect/')],
    }])
  })

  it.each([['', 'Claude'], ['404', '404']])('adds nothing to the page %j', async (id, current) => {
    expect(await headOf(id, current)).toEqual([])
  })
})
