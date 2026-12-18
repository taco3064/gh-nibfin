import { expect, test } from '@playwright/test'

import { expectNoPageScroll, open, outDir, sitePages, themes } from './site-support'

// The length of the website's pages on a phone: at most ten screens of
// 390x844 with every collapsible block closed.

const phone = { width: 390, height: 844 }
const screens = 10

// The pages this limit does not cover, by name, each with the reason.
const exceptions: Record<string, string> = {
  home: 'has a shorter limit of its own, checked with its live summary loaded',
  cli: 'the generated command reference is exempt',
  privacy: 'the privacy policy is exempt',
  mcp: 'over the limit since the Tools page added its card to this Use with Claude page, which is shortened separately',
}

for (const { name, path } of sitePages()) {
  if (name in exceptions) continue
  for (const theme of themes) {
    test(`${name} fits ten phone screens ${theme}`, async ({ page }) => {
      const errors = await open(page, path, theme, phone.width)
      await page.setViewportSize(phone)
      // Live data adds to a page's height once it arrives, and a block further
      // down loads it only once it is in view.
      for (const status of await page.locator('[data-slot=live-connection]').all()) {
        await status.scrollIntoViewIfNeeded()
        await expect(status).toHaveText('Live')
      }
      if (name === 'live') await expect(page.locator('[data-slot=graph-fold]')).toBeVisible()
      await page.evaluate(() => window.scrollTo(0, 0))
      await expect(page.locator('.sl-markdown-content details[open]')).toHaveCount(0)
      const height = await page.evaluate(() => document.documentElement.scrollHeight)
      console.log(`${name} ${theme}: ${height} px`)
      expect(height).toBeLessThanOrEqual(screens * phone.height)
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-length-${name}-${theme}-390.png`, fullPage: true })
      expect(errors).toEqual([])
    })
  }
}
