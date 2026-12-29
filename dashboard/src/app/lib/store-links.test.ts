// The built Home page, and its block of llms-full.txt, links to the connector
// directory and GitHub Marketplace. Get started and Connect link only the
// connector directory, the one route to install Nibfin. Only the plugin install
// on Connect links the plugin directory. CI builds before it tests, so the build
// must be there; a local run without a build skips.

import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import type { Element, Nodes } from 'hast'
import { fromHtml } from 'hast-util-from-html'
import { describe, expect, it } from 'vitest'

import { base, site } from '@/app/llms/testing'
import { pageUrl } from '@/app/llms/url'

import { connectorDirectoryUrl, marketplaceUrl, pluginDirectoryUrl } from './store-links'

const dist = fileURLToPath(new URL('../../../dist-site', import.meta.url))
const full = `${dist}/llms-full.txt`
const listings = [connectorDirectoryUrl, marketplaceUrl]
const pages = [
  { id: 'index', linked: listings, absent: [] },
  { id: 'quick-start', linked: [connectorDirectoryUrl], absent: [marketplaceUrl] },
  { id: 'mcp/connect', linked: [connectorDirectoryUrl], absent: [marketplaceUrl] },
]

const builtPage = (id: string) => readFileSync(`${dist}/${id === 'index' ? '' : `${id}/`}index.html`, 'utf8')

function hrefs(node: Nodes): string[] {
  const own = node.type === 'element' && node.tagName === 'a' ? [String((node as Element).properties.href)] : []
  return 'children' in node ? [...own, ...node.children.flatMap(hrefs)] : own
}

// The text of one page in llms-full.txt: from its page line to the next one.
function textBlock(id: string): string {
  const text = readFileSync(full, 'utf8')
  const start = text.indexOf(`<!-- page: ${pageUrl(id, base, site)} -->\n`)
  expect(start, `llms-full.txt holds ${id}`).toBeGreaterThanOrEqual(0)
  const end = text.indexOf('\n<!-- page: ', start + 1)
  return text.slice(start, end < 0 ? undefined : end)
}

const built = existsSync(full)
if (!built && !process.env.CI) console.warn('Store links output test skipped: run "npm run build" first.')

describe.skipIf(!built && !process.env.CI)('links to the public listings', () => {
  it.each(pages)('are the expected ones on the $id page and in its text version', ({ id, linked, absent }) => {
    const links = hrefs(fromHtml(builtPage(id)))
    const text = textBlock(id)
    for (const url of linked) {
      expect(links).toContain(url)
      expect(text).toContain(url)
    }
    for (const url of absent) {
      expect(links).not.toContain(url)
      expect(text).not.toContain(url)
    }
  })

  it('are each once in the text version of Home', () => {
    const text = textBlock('index')
    for (const url of listings) expect(text.split(url)).toHaveLength(2)
  })

  it.each(['index', 'quick-start', 'mcp', 'mcp/grow-your-helper'])('leave the plugin directory off the %s page and its text version', (id) => {
    expect(hrefs(fromHtml(builtPage(id)))).not.toContain(pluginDirectoryUrl)
    expect(textBlock(id)).not.toContain(pluginDirectoryUrl)
  })

  it('leads Connect with the connector directory and gives no custom connector steps', () => {
    const text = textBlock('mcp/connect')
    const directory = text.indexOf(connectorDirectoryUrl)
    expect(directory).toBeGreaterThanOrEqual(0)
    expect(text.indexOf(pluginDirectoryUrl)).toBeGreaterThan(directory)
    expect(text).not.toMatch(/custom connector/i)
  })

  it('links the plugin directory on Connect only in the plugin install section', () => {
    const text = textBlock('mcp/connect')
    const start = text.indexOf('# Install the Claude Code plugin')
    const section = text.slice(start, text.indexOf('# Install the station plugin', start))
    expect(start).toBeGreaterThanOrEqual(0)
    expect(section).toContain(pluginDirectoryUrl)
    expect(text.split(pluginDirectoryUrl)).toHaveLength(2)
  })

  it('leads the plugin install on Connect with the directory', () => {
    const text = textBlock('mcp/connect')
    const directory = text.indexOf(pluginDirectoryUrl)
    const command = text.indexOf('/plugin install nibfin@nibfin')
    expect(directory).toBeGreaterThanOrEqual(0)
    expect(command).toBeGreaterThan(directory)
  })

  it('keeps the station plugin on the nibfin-core marketplace', () => {
    const text = textBlock('mcp/connect')
    const start = text.indexOf('# Install the station plugin')
    const section = text.slice(start, text.indexOf('# Only on your own machine', start))
    expect(start).toBeGreaterThanOrEqual(0)
    expect(section).toContain('/plugin marketplace add taco3064/nibfin-core\n/plugin install nibfin-station@nibfin')
    expect(section).not.toContain(pluginDirectoryUrl)
  })
})
