import { mkdirSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { expect, test, type Page } from '@playwright/test'

import { app, fits, noOverflow, open, themes, url } from './mcp-app-fixtures'

// The website's in-chat card images: the status card, the Issue card and the
// delivered-trend card of the MCP App, each in the dark and the light theme,
// from the harness host page with the fictional acme/app data. Only the card
// is captured, without the harness page around it. npm run docs-screenshots
// writes them into the tracked src/app/assets/mcp-app/, which the Use with
// Claude page shows; only that script runs this file. The review screenshots
// of the cards are written by mcp-app.spec.ts into .screenshots/.

const assetDir = fileURLToPath(new URL('../src/app/assets/mcp-app/', import.meta.url))
mkdirSync(assetDir, { recursive: true })

// The width of a phone's chat; the page never shows an image wider than this.
test.use({ viewport: { width: 375, height: 900 }, deviceScaleFactor: 2 })

async function capture(page: Page, name: string) {
  // No focus ring or hover state of the clicks that opened the card.
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur())
  await page.mouse.move(0, 0)
  await page.locator('iframe').screenshot({ path: `${assetDir}${name}.png`, animations: 'disabled' })
}

for (const theme of themes) {
  test.describe(theme, () => {
    test('status card', async ({ page }) => {
      const { frame, seen } = await open(page, 'view_person', {}, theme)
      await expect(frame.locator('[data-card="status"]')).toBeVisible()
      await noOverflow(frame)
      await fits(page, frame)
      await capture(page, `status-${theme}`)
      expect(seen.requests).toEqual([])
      expect(seen.errors).toEqual([])
    })

    test('Issue card', async ({ page }) => {
      const { frame, seen } = await open(page, 'view_repo', { repo: app }, theme)
      await frame.locator(`[data-open-issue="${url(app, 26)}"]`).click()
      await expect(frame.locator('[data-card="issue"]')).toBeVisible()
      await noOverflow(frame)
      await fits(page, frame)
      await capture(page, `issue-${theme}`)
      expect(seen.requests).toEqual([])
      expect(seen.errors).toEqual([])
    })

    test('delivered-trend card', async ({ page }) => {
      const { frame, seen } = await open(page, 'view_delivered', { org: 'acme', time_zone: 'Asia/Taipei' }, theme, { delivered: 'week' })
      await expect(frame.locator('[data-card="delivered"]')).toBeVisible()
      await noOverflow(frame)
      await fits(page, frame)
      await capture(page, `delivered-${theme}`)
      expect(seen.requests).toEqual([])
      expect(seen.errors).toEqual([])
    })
  })
}
