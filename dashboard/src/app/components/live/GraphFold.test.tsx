import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, describe, expect, it, vi } from 'vitest'

import type { RepoViewData } from '@/lib/repo-source'

import { GraphFold } from './GraphFold'
import { LivePage } from './LivePage'

// The stream address comes from a build setting that only Astro provides.
vi.mock('@/app/lib/live-url', () => ({ liveUrl: 'wss://live.test/live' }))

const screen = (phone: boolean) => vi.stubGlobal('window', { matchMedia: () => ({ matches: phone }) })
const failed = { code: 'github_api_failed', message: 'HTTP 502' }
const read: RepoViewData = { repo: 'github.com/o/r', issues: [] }
const render = (data = read) => renderToStaticMarkup(<GraphFold data={data}>the graph</GraphFold>)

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
    expect(html).not.toContain('could not be read')
  })

  it('does not fold away a failed Issue read on a phone', () => {
    screen(true)
    expect(render({ ...read, issues: null, issuesError: failed })).toBe('the graph')
  })

  it.each(['blockedByError', 'runsError'])('warns beside the closed block about a %s', (field) => {
    screen(true)
    const issue = { number: 1, title: 't', url: 'u', labels: [], pause: false, pending: false, createdAt: '', blockedBy: [], runs: [], [field]: failed }
    const html = render({ ...read, issues: [issue] })
    expect(html).toContain('<summary>Open Issues and dependency graph</summary>')
    expect(html).toContain('Some blockers or runs could not be read')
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
