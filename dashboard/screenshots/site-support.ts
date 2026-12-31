import { mkdirSync, readdirSync } from 'node:fs'
import { relative } from 'node:path'
import { fileURLToPath } from 'node:url'

import { expect, test, type Page, type WebSocketRoute } from '@playwright/test'

import { introCoverUrl, introEmbedUrl } from '../src/app/lib/intro-video'
import { measureDiagram, type Shown } from './diagram-fit'
import { event, liveData, liveUrl } from './live-site-fixtures'

// Helpers shared by site.spec.ts and the site-<group>.spec.ts files: the
// screenshot folder, the page list, the mocked Worker stream and the page
// opener. A spec never imports another spec, which would register its tests
// twice; they share this module instead.

export const outDir = fileURLToPath(new URL('../.screenshots/', import.meta.url))
mkdirSync(outDir, { recursive: true })

export const widths = [375, 768, 1280, 1920]
export const themes = ['dark', 'light'] as const

export type Theme = (typeof themes)[number]

const docsDir = fileURLToPath(new URL('../src/app/content/docs/', import.meta.url))

// sitePages lists the site's pages from the docs collection directory, with
// the files Starlight's docsLoader loads: Markdown or MDX files whose name does
// not start with an underscore. name is the screenshot name (the slug with "/"
// replaced by "-", "home" for the index) and path is the page's URL under the
// site's base.
export function sitePages(): { name: string; path: string }[] {
  const files = readdirSync(docsDir, { recursive: true, withFileTypes: true })
  return files
    .filter((f) => f.isFile() && /\.(markdown|mdown|mkdn|mkd|mdwn|md|mdx)$/.test(f.name) && !f.name.startsWith('_'))
    .map((f) => {
      const rel = relative(docsDir, `${f.parentPath}/${f.name}`).replace(/\\/g, '/')
      const slug = rel.replace(/\.[^./]+$/, '').replace(/(^|\/)index$/, '')
      return { name: slug === '' ? 'home' : slug.replace(/\//g, '-'), path: slug === '' ? './' : `${slug}/` }
    })
    .sort((a, b) => a.path.localeCompare(b.path))
}

// Worker is the mocked live stream: each connection gets greeting, the stored
// status and then the snapshot as the real Worker sends them, and send reaches
// every open one.
export class Worker {
  sockets: WebSocketRoute[] = []
  greeting: string[] = [event({ event: 'checked', at: new Date().toISOString() }), event({ event: 'snapshot', at: '2026-11-25T08:00:00Z', result: liveData() })]
  send(message: string) {
    for (const ws of this.sockets) ws.send(message)
  }

  close() {
    const open = this.sockets
    this.sockets = []
    for (const ws of open) void ws.close({ code: 1001, reason: 'going away' })
  }
}

export async function mockWorker(page: Page): Promise<Worker> {
  const worker = new Worker()
  await page.routeWebSocket(liveUrl, (ws) => {
    worker.sockets.push(ws)
    for (const m of worker.greeting) ws.send(m)
  })
  return worker
}

// freezeAnimations makes scripts see a reduced-motion preference, so an
// animation that moves by script shows its one static frame and every capture
// has the same picture. CSS media queries and other matchMedia queries are
// unchanged, so CSS motion still runs. A page opened again runs this once per
// earlier open, so the property stays redefinable.
function freezeAnimations() {
  const match = window.matchMedia.bind(window)
  window.matchMedia = (query) => {
    const list = match(query)
    if (query === '(prefers-reduced-motion: reduce)') Object.defineProperty(list, 'matches', { configurable: true, get: () => true })
    return list
  }
}

// A stand-in for the intro video's cover image, at the real one's shape.
const cover = '<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="720"><rect width="1280" height="720" fill="slategray"/></svg>'

// mockIntroVideo answers the requests for the intro video's cover and player
// locally, so no test depends on YouTube.
async function mockIntroVideo(page: Page) {
  await page.route(introCoverUrl, (route) => route.fulfill({ contentType: 'image/svg+xml', body: cover }))
  await page.route(`${new URL(introEmbedUrl).origin}/**`, (route) => route.fulfill({ contentType: 'text/html', body: '<!doctype html><title>player</title>' }))
}

// open loads a page with Starlight's stored theme, the mocked Worker and
// records console errors. Animations stay on their static frame unless motion
// is set; that choice stays on the page for its later loads.
export async function open(page: Page, path: string, theme: Theme, width: number, worker?: Worker, { motion = false } = {}): Promise<string[]> {
  if (!worker) await mockWorker(page)
  await mockIntroVideo(page)
  const errors: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') errors.push(message.text())
  })
  page.on('pageerror', (error) => errors.push(error.message))
  await page.addInitScript((value) => localStorage.setItem('starlight-theme', value), theme)
  if (!motion) await page.addInitScript(freezeAnimations)
  await page.setViewportSize({ width, height: 900 })
  await page.goto(path)
  await page.evaluate(() => document.fonts.ready)
  await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
  return errors
}

export async function expectNoPageScroll(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)
}

// sectionsOpenWithSummary reads every h2 of a page's Markdown content and
// whether the element after it is a summary card with text.
export function sectionsOpenWithSummary(page: Page) {
  return page.locator('.sl-markdown-content h2').evaluateAll((hs) =>
    hs.map((h) => {
      // A generated command section wraps its h2; a Markdown h2 sits in Starlight's heading wrapper.
      const start = h.closest('section[data-command]') ? h : (h.closest('.sl-heading-wrapper') ?? h)
      const next = start.nextElementSibling
      return { id: h.id, summary: !!next && next.matches('.card, [data-slot=summary]') && next.textContent!.trim().length > 'In this section'.length }
    }),
  )
}

// DiagramExpectation is what a page group expects of one of its diagrams.
export interface DiagramExpectation {
  name: string
  caption: string
  items: number
  first: string
  shown: Shown[]
}

// diagramTests registers, for each theme, a test that opens one page at every
// width and checks its diagrams: the page's figure count, and for each named
// figure its caption, its reading list and that the presentation it shows is
// one of the allowed ones. Each figure shows exactly one presentation that fits
// the box it has: the left-to-right drawing, the top-to-bottom one or the
// stacked layout, whichever comes first among those that fit. The fit itself
// and the screenshots are the site-wide check's. prepare runs on each opened
// page before the checks, such as to open the block that holds a diagram.
export function diagramTests(path: string, expected: DiagramExpectation[], prepare?: (page: Page) => Promise<void>) {
  for (const theme of themes) {
    test(`${expected.map((d) => d.name).join(', ')} diagram presentation ${theme}`, async ({ page }) => {
      for (const width of widths) {
        const errors = await open(page, path, theme, width)
        await prepare?.(page)
        await expect(page.locator('main figure[data-slot=diagram]')).toHaveCount(expected.length)
        for (const d of expected) {
          const figure = page.locator(`main figure[data-slot=diagram][data-diagram="${d.name}"]`)
          await expect(figure).toHaveCount(1)
          await expect(figure).toBeVisible()
          await expect(figure.getByText(d.caption, { exact: true })).toHaveCount(1)
          await expect(figure.locator('ol.sr-only > li')).toHaveCount(d.items)
          await expect(figure.locator('ol.sr-only > li').first()).toContainText(d.first)
          const { shown } = await measureDiagram(figure)
          expect(shown, `${d.name} ${width}px ${theme}: one presentation shows`).toHaveLength(1)
          expect(d.shown, `${d.name} ${width}px shows ${shown[0]}`).toContain(shown[0])
        }
        expect(errors).toEqual([])
      }
    })
  }
}
