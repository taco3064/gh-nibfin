import { expect, test, type Page } from '@playwright/test'

import { introEmbedUrl } from '../src/app/lib/intro-video'
import { event } from './live-site-fixtures'
import { expectNoPageScroll, mockWorker, open, outDir, themes, widths, type Theme, type Worker } from './site-support'

// The website's Home page: it stays at most four screens long on a phone with
// its collapsible block closed, the hero has two buttons of one size, one
// filled and one outlined, and the store badges sit in a row below them.

const phone = { width: 390, height: 844 }

const buttons = (page: Page) => page.locator('.hero .actions a')

async function openHome(page: Page, theme: Theme, worker?: Worker): Promise<string[]> {
  const errors = await open(page, './', theme, phone.width, worker)
  await page.setViewportSize(phone)
  // The live summary loads once it is in view, and adds to the page's height.
  const summary = page.locator('[data-slot=live-summary]')
  await summary.scrollIntoViewIfNeeded()
  await expect(summary.locator('[data-slot=live-connection]')).toHaveText('Live')
  await page.evaluate(() => window.scrollTo(0, 0))
  return errors
}

for (const theme of themes) {
  test(`home fits four phone screens ${theme}`, async ({ page }) => {
    const errors = await openHome(page, theme)
    await expect(page.locator('.sl-markdown-content details[open]')).toHaveCount(0)
    expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThanOrEqual(4 * phone.height)
    await expectNoPageScroll(page)
    await page.screenshot({ path: `${outDir}site-home-closed-${theme}-390.png`, fullPage: true })
    expect(errors).toEqual([])
  })

  // A last check over five minutes old gives the live row a longer badge, the
  // tallest state the page shows with data.
  test(`home fits four phone screens with stale live data ${theme}`, async ({ page }) => {
    const worker = await mockWorker(page)
    worker.greeting = [worker.greeting[0]!, event({ event: 'checked', at: new Date(Date.now() - 10 * 60_000).toISOString() })]
    const errors = await openHome(page, theme, worker)
    await expect(page.locator('[data-slot=live-summary]')).toContainText('Stale: over 5 minutes old')
    expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThanOrEqual(4 * phone.height)
    await expectNoPageScroll(page)
    await page.screenshot({ path: `${outDir}site-home-stale-${theme}-390.png`, fullPage: true })
    expect(errors).toEqual([])
  })

  test(`home hero has two equal buttons above the store badges ${theme}`, async ({ page }) => {
    const errors = await openHome(page, theme)
    await expect(buttons(page)).toHaveText(['Quick start', 'How it works'])
    const styles = await buttons(page).evaluateAll((as) =>
      as.map((a) => {
        const style = getComputedStyle(a)
        const clear = 'rgba(0, 0, 0, 0)'
        return { filled: style.backgroundColor !== clear, bordered: parseFloat(style.borderTopWidth) > 0 && style.borderTopColor !== clear }
      }),
    )
    expect(styles.map((s) => s.filled)).toEqual([true, false])
    expect(styles[1]!.bordered).toBe(true)
    const row = page.locator('[data-slot=store-badges]')
    await expect(row).toHaveText(/^Available on\s*Claude\s*GitHub$/)
    for (const width of [390, ...widths]) {
      await page.setViewportSize({ width, height: 900 })
      const [first, second] = await Promise.all([buttons(page).nth(0).boundingBox(), buttons(page).nth(1).boundingBox()])
      expect(Math.abs(first!.width - second!.width), `one width at ${width}px`).toBeLessThanOrEqual(1)
      expect(Math.abs(first!.height - second!.height), `one height at ${width}px`).toBeLessThanOrEqual(1)
      expect(second!.y, `one row at ${width}px`).toBe(first!.y)
      expect((await row.boundingBox())!.y, `badges below the buttons at ${width}px`).toBeGreaterThanOrEqual(first!.y + first!.height)
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-home-top-${theme}-${width}.png` })
      await page.screenshot({ path: `${outDir}site-home-full-${theme}-${width}.png`, fullPage: true })
    }
    const badge = row.getByRole('link', { name: 'Claude connector directory' })
    await badge.hover()
    await badge.focus()
    await row.screenshot({ path: `${outDir}site-home-badge-focus-${theme}.png` })
    expect(errors).toEqual([])
  })

  test(`the home source block opens with the keyboard ${theme}`, async ({ page }) => {
    const errors = await openHome(page, theme)
    const block = page.locator('.sl-markdown-content details')
    await expect(block).toHaveCount(1)
    await expect(block).not.toHaveAttribute('open')
    await block.locator('> summary').focus()
    await page.keyboard.press('Enter')
    await expect(block).toHaveAttribute('open')
    await expect(block.locator('blockquote')).toHaveCount(5)
    await block.screenshot({ path: `${outDir}site-home-block-open-${theme}-390.png` })
    expect(errors).toEqual([])
  })

  test(`home intro video sits beside the three steps and plays on request ${theme}`, async ({ page }) => {
    const playerOrigin = new URL(introEmbedUrl).origin
    const films: string[] = []
    page.on('request', (request) => {
      if (request.url().startsWith(`${playerOrigin}/`)) films.push(request.url())
    })
    const errors = await openHome(page, theme)
    const player = page.locator('.home-steps [data-slot=intro-video]')
    for (const width of [390, ...widths]) {
      await page.setViewportSize({ width, height: 900 })
      await player.scrollIntoViewIfNeeded()
      const video = (await player.boundingBox())!
      const cards = (await page.locator('.home-step-cards').boundingBox())!
      expect(Math.abs(video.width / video.height - 16 / 9), `16:9 at ${width}px`).toBeLessThanOrEqual(0.02)
      const credit = (await page.locator('.home-steps [data-slot=intro-video-block] p').boundingBox())!
      expect(credit.y, `the line is below the video at ${width}px`).toBeGreaterThanOrEqual(video.y + video.height)
      expect(credit.x, `the line starts in the video's column at ${width}px`).toBeGreaterThanOrEqual(video.x - 0.5)
      expect(credit.x + credit.width, `the line ends in the video's column at ${width}px`).toBeLessThanOrEqual(video.x + video.width + 0.5)
      // The cover's caption sits at the bottom centre (about x 32-68 %, y 87-95 %).
      const label = (await player.locator('span').first().boundingBox())!
      const hitsCaption = label.y + label.height > video.y + video.height * 0.87 && label.x < video.x + video.width * 0.68 && label.x + label.width > video.x + video.width * 0.32
      expect(hitsCaption, `the label stays off the cover caption at ${width}px`).toBe(false)
      if (width === 390) expect(credit.y + credit.height, 'the line is above the cards').toBeLessThanOrEqual(cards.y)
      if (width === 390) expect(video.y + video.height, 'above the cards').toBeLessThanOrEqual(cards.y)
      if (width >= 1280) expect(video.x + video.width, `left of the cards at ${width}px`).toBeLessThanOrEqual(cards.x)
      await expectNoPageScroll(page)
      await page.locator('.home-steps').screenshot({ path: `${outDir}site-home-steps-${theme}-${width}.png` })
    }
    await player.focus()
    await page.locator('.home-steps').screenshot({ path: `${outDir}site-home-video-focus-${theme}.png` })
    expect(films).toEqual([])

    // A click on a cover that is only partly in view leaves the page where it is.
    await openHome(page, theme)
    await player.scrollIntoViewIfNeeded()
    await expect(page.locator('astro-island[ssr]:has([data-slot=intro-video])')).toHaveCount(0)
    const top = await player.evaluate((el) => {
      const box = el.getBoundingClientRect()
      window.scrollTo({ top: window.scrollY + box.top + box.height / 2 - window.innerHeight, behavior: 'instant' })
      return window.scrollY
    })
    expect(top, 'the page is scrolled').toBeGreaterThan(0)
    const half = (await player.boundingBox())!
    await page.mouse.click(half.x + half.width / 2, half.y + 10)
    await expect(page.locator('.home-steps iframe[data-slot=intro-video]')).toBeFocused()
    expect(await page.evaluate(() => window.scrollY)).toBe(top)

    for (const start of [() => player.click(), () => player.press('Enter'), () => player.press('Space')]) {
      await openHome(page, theme)
      await player.scrollIntoViewIfNeeded()
      // The button answers only once its island has hydrated.
      await expect(page.locator('astro-island[ssr]:has([data-slot=intro-video])')).toHaveCount(0)
      films.length = 0
      await start()
      await expect(page.locator('.home-steps iframe[data-slot=intro-video]')).toBeFocused()
      await expect.poll(() => films.length).toBeGreaterThan(0)
    }
    expect(errors).toEqual([])
  })
}
