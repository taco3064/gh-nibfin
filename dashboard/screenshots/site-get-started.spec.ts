import { expect, test } from '@playwright/test'

import { connectorDirectoryUrl, marketplaceUrl } from '../src/app/lib/store-links'
import { borderScanExceptions, unevenRoundedBorders } from './border-scan'
import { expectNoPageScroll, open, outDir, themes } from './site-support'

// The Get started group of the website: Quick start and Organization.

// The Expressive Code frame parts the scan exempts exist on Quick start and
// would be reported without the exception, so the exception list stays exact.
test('the rounded-border scan exempts only the Expressive Code frame', async ({ page }) => {
  const errors = await open(page, 'quick-start/', 'dark', 1280)
  for (const sel of borderScanExceptions) await expect(page.locator(sel).first(), sel).toBeAttached()
  expect(await unevenRoundedBorders(page)).toEqual([])
  expect((await unevenRoundedBorders(page, undefined, [])).length, 'frame parts without the exception').toBeGreaterThan(0)
  expect(errors).toEqual([])
})

// Get started shows its setup-step diagram, Organizations its four-step one,
// and every collapsible block starts closed.
for (const [path, diagram] of [
  ['quick-start/', 'get-started'],
  ['organization/', 'organization'],
] as const) {
  test(`${path} leads with its diagram and starts its details closed`, async ({ page }) => {
    const errors = await open(page, path, 'dark', 375)
    await expect(page.locator(`figure[data-diagram="${diagram}"]`)).toBeVisible()
    expect(await page.locator('main details[open]').count()).toBe(0)
    expect(errors).toEqual([])
  })
}

test('quick-start/ drops the first Issue from its steps and links the usage and connector notes', async ({ page }) => {
  const errors = await open(page, 'quick-start/', 'dark', 390)
  await expect(page.locator('figure[data-diagram="get-started"]')).not.toContainText('Run the first Issue')
  await expect(page.locator('main h2', { hasText: 'Run the first Issue' })).toHaveText('Run the first Issue')
  await expect(page.locator('main a[href$="/setup/stations/#what-more-concurrent-jobs-cost"]').first()).toBeVisible()
  await expect(page.locator('main a[href$="/how-it-works/security/#the-claude-login-and-connectors"]').first()).toBeVisible()
  expect(errors).toEqual([])
})

test('quick-start/ ends with the full-removal section', async ({ page }) => {
  const errors = await open(page, 'quick-start/', 'dark', 390)
  await expect(page.locator('main h2').last()).toHaveText('Remove Nibfin completely')
  await expect(page.locator('#remove-nibfin-completely')).toHaveText('Remove Nibfin completely')
  const text = await page.locator('main').innerText()
  expect(text).toContain('gh nibfin station remove claude --delete-login')
  expect(text).toContain('gh extension remove nibfin')
  expect(await page.locator('main details[open]').count()).toBe(0)
  expect(errors).toEqual([])
})

test('quick-start/ links the connector directory and not GitHub Marketplace', async ({ page }) => {
  for (const theme of themes) {
    for (const width of [375, 768, 1280, 1920]) {
      const errors = await open(page, 'quick-start/', theme, width)
      await expect(page.locator(`main a[href="${connectorDirectoryUrl}"]`)).toBeVisible()
      await expect(page.locator(`main a[href="${marketplaceUrl}"]`)).toHaveCount(0)
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-quick-start-listings-${theme}-${width}.png`, fullPage: true })
      expect(errors).toEqual([])
    }
  }
})

test('quick-start/ links its first uses of the core terms to Key terms', async ({ page }) => {
  const errors = await open(page, 'quick-start/', 'dark', 1280)
  const links = page.locator('.sl-markdown-content a[href$="how-it-works/#key-terms"]')
  expect(await links.count()).toBeGreaterThanOrEqual(4)
  // The count alone would not notice the plugin section's first "Proposal".
  const plugin = page.locator('.sl-markdown-content .sl-heading-wrapper:has(> #add-the-recommended-plugin) + p')
  await expect(plugin.locator('a[href$="how-it-works/#key-terms"]')).toHaveText('Proposal')
  expect(errors).toEqual([])
})
