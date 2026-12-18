import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { GraphFold } from './GraphFold'
import { LivePage } from './LivePage'

// The stream address comes from a build setting that only Astro provides.
vi.mock('@/app/lib/live-url', () => ({ liveUrl: 'wss://live.test/live' }))

const screen = (phone: boolean) => vi.stubGlobal('window', { matchMedia: () => ({ matches: phone }) })
const render = () => renderToStaticMarkup(<GraphFold>the graph</GraphFold>)

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('GraphFold', () => {
  it('starts closed on a phone, without rendering the graph', () => {
    screen(true)
    const html = render()
    expect(html).toContain('<summary>Open Issues and dependency graph</summary>')
    expect(html).not.toContain('open=""')
    expect(html).not.toContain('the graph')
  })

  it('shows the graph as it is on a wider screen', () => {
    screen(false)
    expect(render()).toBe('the graph')
  })
})

describe('LivePage', () => {
  it('leads with the summary, capacity and repositories before any data', () => {
    const html = renderToStaticMarkup(<LivePage />)
    expect(html.indexOf('>Summary</h2>')).toBeLessThan(html.indexOf('>Capacity</h2>'))
    expect(html.indexOf('>Capacity</h2>')).toBeLessThan(html.indexOf('>Repositories</h2>'))
    expect(html).not.toContain('graph-fold')
  })
})
