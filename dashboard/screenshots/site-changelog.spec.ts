import { expect, test } from '@playwright/test'

import { expectNoPageScroll, open, outDir, themes } from './site-support'

// The Changelog page of the website's reference group, built without a GitHub
// token, so it shows the sample data. The site-wide checks already screenshot
// it at every width with its blocks closed.

test('the changelog opens a week and links its releases and Issues', async ({ page }) => {
  for (const theme of themes) {
    const errors = await open(page, 'changelog/', theme, 1280)
    const content = page.locator('.sl-markdown-content')
    await expect(content.getByText('Sample data.')).toBeVisible()
    await expect(content.locator('details[open]')).toHaveCount(0)
    await expect(content.locator('details[data-week]')).toHaveCount(8)
    await expect(content.getByRole('link', { name: 'v0.7.0' })).toHaveAttribute('href', 'https://github.com/taco3064/gh-nibfin/releases/tag/v0.7.0')
    await expect(content.getByRole('link', { name: 'Verification run' }).first()).toHaveAttribute('href', /\/nibfin-e2e\/actions\/runs\/\d+$/)
    const week = content.locator('details[data-week]').first()
    await week.locator('summary').click()
    await expect(week.getByRole('link', { name: '#102' })).toHaveAttribute('href', 'https://github.com/taco3064/gh-nibfin/issues/102')
    await content.locator('details', { hasText: 'Older releases' }).locator('summary').click()
    await expectNoPageScroll(page)
    await page.screenshot({ path: `${outDir}site-changelog-open-${theme}-1280.png`, fullPage: true })
    expect(errors).toEqual([])
  }
})

test('the changelog fits ten phone screens without sideways scroll', async ({ page }) => {
  for (const theme of themes) {
    const errors = await open(page, 'changelog/', theme, 390)
    await page.setViewportSize({ width: 390, height: 844 })
    expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThanOrEqual(10 * 844)
    await expectNoPageScroll(page)
    await page.screenshot({ path: `${outDir}site-changelog-closed-${theme}-390.png`, fullPage: true })
    expect(errors).toEqual([])
  }
})
