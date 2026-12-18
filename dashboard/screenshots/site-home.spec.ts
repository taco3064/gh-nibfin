import { expect, test, type Page } from '@playwright/test'

import { expectNoPageScroll, open, outDir, themes, type Theme } from './site-support'

// The website's Home page: it stays at most six screens long on a phone with
// its collapsible blocks closed, Quick start is the only filled button, and the
// two store links are outline buttons in the same row.

const phone = { width: 390, height: 844 }

const buttons = (page: Page) => page.locator('.hero .actions a')

// The top of each hero button; buttons of one row share it.
const rows = async (page: Page) => new Set(await buttons(page).evaluateAll((as) => as.map((a) => Math.round(a.getBoundingClientRect().top))))

async function openHome(page: Page, theme: Theme): Promise<string[]> {
  const errors = await open(page, './', theme, phone.width)
  await page.setViewportSize(phone)
  // The live summary loads once it is in view, and adds to the page's height.
  const summary = page.locator('[data-slot=live-summary]')
  await summary.scrollIntoViewIfNeeded()
  await expect(summary.locator('[data-slot=live-connection]')).toHaveText('Live')
  await page.evaluate(() => window.scrollTo(0, 0))
  return errors
}

for (const theme of themes) {
  test(`home fits six phone screens ${theme}`, async ({ page }) => {
    const errors = await openHome(page, theme)
    await expect(page.locator('.sl-markdown-content details[open]')).toHaveCount(0)
    expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThanOrEqual(6 * phone.height)
    await expectNoPageScroll(page)
    await page.screenshot({ path: `${outDir}site-home-closed-${theme}-390.png`, fullPage: true })
    expect(errors).toEqual([])
  })

  test(`home hero has one filled button and outline store buttons ${theme}`, async ({ page }) => {
    const errors = await openHome(page, theme)
    const styles = await buttons(page).evaluateAll((as) =>
      as.map((a) => {
        const style = getComputedStyle(a)
        const clear = 'rgba(0, 0, 0, 0)'
        return { filled: style.backgroundColor !== clear, bordered: parseFloat(style.borderTopWidth) > 0 && style.borderTopColor !== clear }
      }),
    )
    expect(styles.map((s) => s.filled)).toEqual([true, false, false, false])
    for (const store of styles.slice(2)) expect(store.bordered).toBe(true)
    expect((await rows(page)).size, 'the buttons wrap on a phone').toBeGreaterThan(1)
    await expectNoPageScroll(page)
    for (const width of [1024, 1280, 1920]) {
      await page.setViewportSize({ width, height: 900 })
      expect((await rows(page)).size, `one row at ${width}px`).toBe(1)
      await expectNoPageScroll(page)
    }
    expect(errors).toEqual([])
  })

  test(`a home block opens with the keyboard ${theme}`, async ({ page }) => {
    const errors = await openHome(page, theme)
    const blocks = page.locator('.sl-markdown-content details.fold')
    const first = blocks.first()
    await first.locator('> summary').focus()
    await page.keyboard.press('Enter')
    await expect(first).toHaveAttribute('open')
    // Its neighbour in the card grid keeps its own height on a wide screen.
    await page.setViewportSize({ width: 1280, height: 900 })
    const [opened, closed] = await Promise.all([first.boundingBox(), blocks.nth(1).boundingBox()])
    expect(closed!.height).toBeLessThan(opened!.height)
    await first.screenshot({ path: `${outDir}site-home-block-open-${theme}-1280.png` })
    expect(errors).toEqual([])
  })
}
