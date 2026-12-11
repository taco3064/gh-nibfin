import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { DataSourceContext } from '@/lib/data-source'
import { fakeSource } from '@/lib/testing'
import config from '@/../vite.config'

import { McpApp, openingView } from './App'
import { contractVersion } from './contract'

describe('openingView', () => {
  it('follows the tool that opened the view', () => {
    expect(openingView({ tool: 'view_repo', args: {} })).toBe('repo')
    expect(openingView({ tool: 'view_hosts', args: {} })).toBe('station')
    expect(openingView({ tool: 'view_person', args: {} })).toBe('person')
    expect(openingView(undefined)).toBe('person')
  })
})

describe('McpApp', () => {
  const source = fakeSource({ localData: false, readStatus: () => new Promise(() => {}) })
  const html = (opening?: Parameters<typeof McpApp>[0]['opening']) =>
    renderToStaticMarkup(
      <DataSourceContext value={source}>
        <McpApp opening={opening} />
      </DataSourceContext>,
    )

  it('says the view is refreshed by hand and has no theme control or session', () => {
    const h = html()
    expect(h).toContain('Updates on Refresh')
    expect(h).toContain('data-action="refresh"')
    expect(h).not.toContain('Theme')
  })

  it('opens the tab of the opening tool', () => {
    expect(html({ tool: 'view_hosts', args: {} })).toMatch(/data-state="active"[^>]*>(<svg[^>]*>.*?<\/svg>)?Station/)
  })
})

describe('contract tag', () => {
  it('writes the contract version into the file head', async () => {
    const resolved = typeof config === 'function' ? await config({ mode: 'mcp-app', command: 'build' }) : await config
    const tag = (resolved.plugins ?? []).flat().find((p) => p && 'name' in p && p.name === 'nibfin-mcp-app-contract')
    const hook = tag && 'transformIndexHtml' in tag ? tag.transformIndexHtml : undefined
    const fn = typeof hook === 'function' ? hook : hook && 'handler' in hook ? hook.handler : undefined
    const tags = await (fn as unknown as () => Promise<{ tag: string; attrs: Record<string, string> }[]>)()
    expect(tags).toEqual([{ tag: 'meta', attrs: { name: 'nibfin-mcp-app-contract', content: String(contractVersion) }, injectTo: 'head' }])
    expect(Number.isInteger(contractVersion) && contractVersion > 0).toBe(true)
  })
})
