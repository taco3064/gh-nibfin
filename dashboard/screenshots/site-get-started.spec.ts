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
