import { expect, test } from '@playwright/test'

import { borderScanExceptions, unevenRoundedBorders } from './border-scan'
import { open } from './site-support'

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

// Get started shows its seven-step diagram, Organizations its three-step one,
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
