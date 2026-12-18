// What search engines and link previews read in the built site: every docs
// page's head tags and the sitemap. CI builds before it tests, so the build
// must be there; a local run without a build skips. A build with
// WEBSITE_GOOGLE_SITE_VERIFICATION set is tested with the same value set.

import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import type { Element, Nodes } from 'hast'
import { fromHtml } from 'hast-util-from-html'
import { describe, expect, it } from 'vitest'

import { siteDescription, siteTitle } from '@/app/llms/site'
import { base, docsSources, site } from '@/app/llms/testing'
import { pageUrl } from '@/app/llms/url'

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

  it.each(pages)('gives $url its head tags', ({ url, source }) => {
    const page = readPage(url)
    expect(page.titles).toEqual([expect.stringMatching(/\S/)])
    expect(page.canonicals).toEqual([url])
    for (const key of ['description', 'og:title', 'og:type', 'og:url', 'og:locale', 'og:description', 'og:site_name']) {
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

    expect(page.meta('google-site-verification')).toEqual(verification ? [verification] : [])
    expect(page.jsonLd).toHaveLength(url === root ? 1 : 0)
    expectSearchIcons(page.icons)
  })

  it('gives the 404 page a search-sized icon', () => {
    expectSearchIcons(readPage(root, `${dist}/404.html`).icons)
  })

  it('has a 1200×630 default share image', () => {
    expect(pngSize(shareImage)).toEqual([1200, 630])
  })

  it('names the site once in the Home page titles', () => {
    const page = readPage(root)
    expect(page.titles).toEqual([siteTitle])
    expect(page.meta('og:title')).toEqual([siteTitle])
    expect(page.meta('twitter:title')).toEqual([siteTitle])
    expect(JSON.parse(page.jsonLd[0]).name).toBe(siteTitle)
  })

  it('describes Nibfin in JSON-LD on the Home page', () => {
    expect(JSON.parse(readPage(root).jsonLd[0])).toEqual({
      '@context': 'https://schema.org',
      '@type': 'SoftwareApplication',
      name: siteTitle,
      description: siteDescription,
      url: root,
      sameAs: 'https://github.com/taco3064/gh-nibfin',
    })
  })
})
