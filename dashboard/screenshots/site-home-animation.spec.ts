import { expect, test, type Page } from '@playwright/test'

import { animation, openMoving, stepOf, waitForStep } from './animation-support'
import { expectNoPageScroll, open, outDir, themes, widths } from './site-support'

// The Home page's opening animation: it follows the hero and its badges, steps only in view,
// pauses on demand and shows one static frame under reduced motion.

const home = (page: Page) => animation(page, 'home')

test('home animation follows the store badges under the hero', async ({ page }) => {
  const errors = await open(page, './', 'dark', 1280)
  const content = page.locator('.sl-markdown-content')
  await expect(content.locator('> :first-child')).toHaveAttribute('data-slot', 'store-badges')
  await expect(content.locator('> :nth-child(2) figure[data-animation=home]')).toHaveCount(1)
  expect(errors).toEqual([])
})

test('home animation steps in view and stops out of view', async ({ page }) => {
  const errors = await openMoving(page, './', 'home', 'dark', 1280)
  await waitForStep(page, 'home', 2)
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
  await expect(home(page)).toHaveAttribute('data-state', 'offscreen')
  const stopped = await stepOf(page, 'home')
  await page.waitForTimeout(4000)
  expect(await stepOf(page, 'home')).toBe(stopped)
  await home(page).scrollIntoViewIfNeeded()
  await expect(home(page)).toHaveAttribute('data-state', 'playing')
  await waitForStep(page, 'home', stopped + 1)
  expect(errors).toEqual([])
})

test('home animation pauses and plays with the keyboard', async ({ page }) => {
  const errors = await openMoving(page, './', 'home', 'light', 1280)
  const button = home(page).getByRole('button')
  await expect(button).toHaveText('Pause')
  await button.focus()
  await page.keyboard.press('Enter')
  await expect(home(page)).toHaveAttribute('data-state', 'paused')
  await expect(button).toHaveText('Play')
  const paused = await stepOf(page, 'home')
  // The pause outlasts scrolling away and back.
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
  await home(page).scrollIntoViewIfNeeded()
  await page.waitForTimeout(4000)
  expect(await stepOf(page, 'home')).toBe(paused)
  await expect(home(page)).toHaveAttribute('data-state', 'paused')
  await button.focus()
  await page.keyboard.press('Space')
  await waitForStep(page, 'home', paused + 1)
  expect(errors).toEqual([])
})

test('home animation holds its static frame under reduced motion', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const errors = await open(page, './', 'dark', 1280, undefined, { motion: true })
  await home(page).scrollIntoViewIfNeeded()
  // The island is hydrated, so the missing button is not just a missing script.
  await expect(page.locator('astro-island:has(figure[data-animation=home])')).not.toHaveAttribute('ssr')
  await expect(home(page)).toHaveAttribute('data-state', 'static')
  await expect(home(page).getByRole('button')).toHaveCount(0)
  await page.waitForTimeout(4000)
  expect(await stepOf(page, 'home')).toBe(0)
  await home(page).screenshot({ path: `${outDir}site-home-animation-static-dark-1280.png` })
  // The system setting takes effect without a reload, both ways.
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await expect(home(page)).toHaveAttribute('data-state', 'playing')
  await waitForStep(page, 'home', 1)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await expect(home(page)).toHaveAttribute('data-state', 'static')
  await expect(home(page)).toHaveAttribute('data-step', '0')
  expect(errors).toEqual([])
})

for (const theme of themes) {
  test(`home animation fits every width ${theme}`, async ({ page }) => {
    const errors = await openMoving(page, './', 'home', theme, 390)
    await page.setViewportSize({ width: 390, height: 844 })
    // Pausing at a set step keeps the capture the same from run to run.
    await waitForStep(page, 'home', 1)
    await home(page).getByRole('button', { name: 'Pause' }).click()
    await expect(home(page)).toHaveAttribute('data-step', '1')
    // Let the last move finish.
    await page.waitForTimeout(800)
    const height = (await home(page).boundingBox())!.height
    expect(height).toBeLessThanOrEqual(420)
    for (const width of [390, ...widths]) {
      await page.setViewportSize({ width, height: 900 })
      await expectNoPageScroll(page)
      // No stage name, chat bubble or "Blocked by" text is cut off.
      const clipped = await home(page)
        .locator('[data-slot=stages] li, [data-slot=chat-message], [data-slot=blocked-by]')
        .evaluateAll((els) =>
          els
            .filter((e) => (e as HTMLElement).offsetParent !== null)
            .filter((e) => {
              const box = e.getBoundingClientRect()
              const frame = e.closest('[data-slot=chat], [data-slot=board]')!.getBoundingClientRect()
              return e.scrollWidth > e.clientWidth + 1 || box.top < frame.top || box.bottom > frame.bottom || box.right > frame.right
            })
            .map((e) => e.textContent),
        )
      expect(clipped, `${width}px`).toEqual([])
      await home(page).screenshot({ path: `${outDir}site-home-animation-${theme}-${width}.png` })
    }
    expect(errors).toEqual([])
  })
}
