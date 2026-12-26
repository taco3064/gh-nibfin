// What search engines and link previews read in the built site: every docs
// page's head tags, the sitemap and robots.txt. CI builds before it tests, so
// the build must be there; a local run without a build skips. A build with
// WEBSITE_GOOGLE_SITE_VERIFICATION set is tested with the same value set.

import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import type { Element, Nodes } from 'hast'
import { fromHtml } from 'hast-util-from-html'
import { describe, expect, it, vi } from 'vitest'

import { connectorDirectoryUrl, marketplaceUrl } from '@/app/lib/store-links'
import { homeTitle, siteDescription, siteTitle } from '@/app/llms/site'
import { base, docsSources, site } from '@/app/llms/testing'
import { pageUrl } from '@/app/llms/url'
import { GET as robotsTxt } from '@/app/pages/robots.txt'
import { repos } from '@/worker/state'

const dist = fileURLToPath(new URL('../../dist-site', import.meta.url))
const root = pageUrl('index', base, site)
const shareImage = `${root}share-image.png`
const verification = process.env.WEBSITE_GOOGLE_SITE_VERIFICATION?.trim()

// The file the build writes for a URL of the site.
function builtFile(url: string): string {
  expect(url.startsWith(root), `${url} is under ${root}`).toBe(true)
  return `${dist}/${url.slice(root.length)}`
}

function elements(node: Nodes, tagName: string): Element[] {
  const found = node.type === 'element' && node.tagName === tagName ? [node] : []
  return 'children' in node ? [...found, ...node.children.flatMap((child) => elements(child, tagName))] : found
}

const text = (element: Element) => element.children.map((c) => (c.type === 'text' ? c.value : '')).join('')

// A PNG's IHDR chunk holds the width and height at bytes 16 and 20.
function pngSize(url: string) {
  const png = readFileSync(builtFile(url))
  expect(png.toString('latin1', 1, 4), `${url} is a PNG`).toBe('PNG')
  return [png.readUInt32BE(16), png.readUInt32BE(20)]
}

function readPage(url: string, file = `${builtFile(url)}index.html`) {
  const document = fromHtml(readFileSync(file, 'utf8'))
  const [head] = elements(document, 'head')
  const metas = elements(head, 'meta')
  return {
    // rel is a list of tokens; apple-touch-icon is a token of its own.
    icons: elements(head, 'link')
      .map((l) => ({ rel: (l.properties.rel ?? []) as string[], href: String(l.properties.href) }))
      .filter((l) => l.rel.includes('icon')),
    titles: elements(head, 'title').map(text),
    canonicals: elements(head, 'link')
      .filter((l) => String(l.properties.rel) === 'canonical')
      .map((l) => l.properties.href),
    keys: metas.map((m) => String(m.properties.name ?? m.properties.property)),
    meta: (key: string) =>
      metas.filter((m) => m.properties.name === key || m.properties.property === key).map((m) => String(m.properties.content)),
    jsonLd: elements(document, 'script')
      .filter((s) => s.properties.type === 'application/ld+json')
      .map(text),
  }
}

// Every icon a page declares must meet Google Search's site icon rules: an
// existing square PNG whose side is a multiple of 48 px.
function expectSearchIcons(icons: { rel: string[]; href: string }[]) {
  expect(icons.map((i) => i.rel.join(' '))).toContain('icon')
  for (const { href } of icons) {
    const url = new URL(href, root).href
    const [width, height] = pngSize(url)
    expect(height, `${url} is square`).toBe(width)
    expect(width % 48, `${url} side ${width}`).toBe(0)
  }
}

const locations = (file: string) => [...readFileSync(file, 'utf8').matchAll(/<loc>([^<]*)<\/loc>/g)].map((m) => m[1])

const pages = docsSources()

const built = existsSync(`${dist}/sitemap-index.xml`)
if (!built && !process.env.CI) console.warn('Search output test skipped: run "npm run build" first.')

describe.skipIf(!built && !process.env.CI)('built site for search engines', () => {
  it('lists exactly the docs pages in the sitemap', () => {
    const listed = locations(`${dist}/sitemap-index.xml`).flatMap((sitemap) => locations(builtFile(sitemap)))
    expect(listed.sort()).toEqual(pages.map((p) => p.url).sort())
  })

  it('lets every crawler read the whole site and names its sitemap in robots.txt', () => {
    const sitemap = `${root}sitemap-index.xml`
    expect(readFileSync(builtFile(`${root}robots.txt`), 'utf8')).toBe(`User-agent: *\nAllow: /\n\nSitemap: ${sitemap}\n`)
    expect(existsSync(builtFile(sitemap)), sitemap).toBe(true)
  })

  it.each(pages)('gives $url its head tags', ({ url, source, title, description, searchTitle }) => {
    const page = readPage(url)
    const shared = url === root ? homeTitle : searchTitle || title
    expect(page.titles).toEqual([url === root ? homeTitle : `${shared} | ${siteTitle}`])
    expect(page.meta('og:title')).toEqual([shared])
    expect(page.meta('twitter:title')).toEqual(url === root || searchTitle ? [shared] : [])
    expect(page.meta('og:type')).toEqual([url === root ? 'website' : 'article'])
    expect(page.meta('description')).toEqual([description])
    expect(page.meta('og:description')).toEqual([description])
    expect(page.canonicals).toEqual([url])
    for (const key of ['og:url', 'og:locale', 'og:site_name']) {
      expect(page.meta(key), key).toEqual([expect.stringMatching(/\S/)])
    }
    expect(page.meta('twitter:card')).toEqual(['summary_large_image'])

    for (const key of ['og:image', 'twitter:image']) {
      const images = page.meta(key)
      expect(images, key).toHaveLength(1)
      // A page may name its own image in its frontmatter.
      if (!source.includes(key)) expect(images).toEqual([shareImage])
      expect(existsSync(builtFile(images[0])), images[0]).toBe(true)
    }

    // The default image's size and alternative text follow it directly.
    if (!source.includes('og:image')) {
      const at = page.keys.indexOf('og:image')
      expect(page.keys.slice(at, at + 4)).toEqual(['og:image', 'og:image:width', 'og:image:height', 'og:image:alt'])
      expect(page.meta('og:image:width')).toEqual(['1200'])
      expect(page.meta('og:image:height')).toEqual(['630'])
      expect(page.meta('og:image:alt')).toEqual([expect.stringMatching(/\S/)])
    }

    expect(page.meta('google-site-verification')).toEqual(verification ? [verification] : [])
    expect(page.jsonLd).toHaveLength(1)
    const data = JSON.parse(page.jsonLd[0])
    expect(data['@type']).toBe(url === root ? 'SoftwareApplication' : 'BreadcrumbList')
    if (url !== root) {
      const items = data.itemListElement as { position: number; name: string; item: string }[]
      expect([2, 3]).toContain(items.length)
      expect(items.map((i) => i.position)).toEqual(items.map((_, i) => i + 1))
      expect(items[0]).toMatchObject({ name: siteTitle, item: root })
      expect(items.at(-1)).toMatchObject({ item: url })
    }
    expectSearchIcons(page.icons)
  })

  it('gives the 404 page a search-sized icon', () => {
    expectSearchIcons(readPage(root, `${dist}/404.html`).icons)
  })

  it('has a 1200×630 default share image', () => {
    expect(pngSize(shareImage)).toEqual([1200, 630])
  })

  it('names the site once in the Home page title', () => {
    expect(homeTitle.split(siteTitle)).toHaveLength(2)
    expect(readFileSync(builtFile(`${root}llms.txt`), 'utf8').split('\n')[0]).toBe(`# ${homeTitle}`)
  })

  it('follows the sidebar groups in the breadcrumbs', () => {
    const trail = (id: string) =>
      JSON.parse(readPage(pageUrl(id, base, site)).jsonLd[0]).itemListElement.map((i: { name: string }) => i.name)
    expect(trail('mcp/connect')).toEqual([siteTitle, 'Use with Claude', 'Connect'])
    expect(trail('mcp')).toEqual([siteTitle, 'Use with Claude'])
    expect(trail('faq')).toEqual([siteTitle, 'FAQ'])
    expect(readPage(root, `${dist}/404.html`).jsonLd).toEqual([])
  })

  it('describes the Nibfin app in JSON-LD on the Home page', () => {
    expect(JSON.parse(readPage(root).jsonLd[0])).toEqual({
      '@context': 'https://schema.org',
      '@type': 'SoftwareApplication',
      name: homeTitle,
      description: siteDescription,
      url: root,
      applicationCategory: 'DeveloperApplication',
      operatingSystem: 'Linux, macOS, Windows',
      offers: { '@type': 'Offer', price: 0 },
      sameAs: [marketplaceUrl, connectorDirectoryUrl, ...repos.map((repo) => `https://github.com/${repo}`)],
    })
  })
})

// The built-site tests above see only the origin and base path of that build.
it('names the sitemap under another origin and base path in robots.txt', async () => {
  vi.stubEnv('SITE', 'https://example.com')
  vi.stubEnv('BASE_URL', '/docs/')
  const response = await (robotsTxt as () => Response)()
  vi.unstubAllEnvs()
  expect(response.headers.get('Content-Type')).toBe('text/plain; charset=utf-8')
  expect(await response.text()).toBe('User-agent: *\nAllow: /\n\nSitemap: https://example.com/docs/sitemap-index.xml\n')
})
