import { expect, test, type Page } from '@playwright/test'

import { animation, openMoving, stepOf, waitForStep } from './animation-support'
import { expectNoPageScroll, open, outDir, themes, widths } from './site-support'

// The Stations page's animation: it sits below the station diagram, steps only
// in view, pauses on demand and shows one static frame under reduced motion.

const path = 'setup/stations/'

const name = 'station'
const station = (page: Page) => animation(page, name)

const toTop = (page: Page) => page.evaluate(() => window.scrollTo(0, 0))
const toEnd = (page: Page) => page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))

test('station animation directly follows the station diagram', async ({ page }) => {
  const errors = await open(page, path, 'dark', 1280)
  const diagram = (await page.locator('main figure[data-slot=diagram]').boundingBox())!
  const box = (await station(page).boundingBox())!
  const gap = box.y - (diagram.y + diagram.height)
  expect(gap).toBeGreaterThanOrEqual(16)
  expect(gap).toBeLessThanOrEqual(32)
  // The text after the two figures keeps the page's space between blocks.
  const after = (await page.locator('.sl-markdown-content > p').nth(1).boundingBox())!
  expect(after.y - (box.y + box.height)).toBeGreaterThanOrEqual(15)
  expect(errors).toEqual([])
})

test('station animation steps in view and stops out of view', async ({ page }) => {
  const errors = await openMoving(page, path, name, 'dark', 1280)
  await waitForStep(page, name, 2)
  await toEnd(page)
  await expect(station(page)).toHaveAttribute('data-state', 'offscreen')
  const stopped = await stepOf(page, name)
  await page.waitForTimeout(3500)
  expect(await stepOf(page, name)).toBe(stopped)
  await station(page).scrollIntoViewIfNeeded()
  await expect(station(page)).toHaveAttribute('data-state', 'playing')
  await waitForStep(page, name, stopped + 1)
  expect(errors).toEqual([])
})

test('station animation pauses and plays', async ({ page }) => {
  const errors = await openMoving(page, path, name, 'light', 1280)
  const button = station(page).getByRole('button')
  await expect(button).toHaveText('Pause')
  await button.click()
  await expect(station(page)).toHaveAttribute('data-state', 'paused')
  await expect(button).toHaveText('Play')
  const paused = await stepOf(page, name)
  // The pause outlasts scrolling away and back.
  await toTop(page)
  await toEnd(page)
  await station(page).scrollIntoViewIfNeeded()
  await page.waitForTimeout(3500)
  expect(await stepOf(page, name)).toBe(paused)
  await button.click()
  await waitForStep(page, name, paused + 1)
  expect(errors).toEqual([])
})

test('station animation holds its static frame under reduced motion', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const errors = await open(page, path, 'dark', 1280, undefined, { motion: true })
  await station(page).scrollIntoViewIfNeeded()
  // The island is hydrated, so the missing button is not just a missing script.
  await expect(page.locator('astro-island:has(figure[data-animation=station])')).not.toHaveAttribute('ssr')
  await expect(station(page)).toHaveAttribute('data-state', 'static')
  await expect(station(page).getByRole('button')).toHaveCount(0)
  await page.waitForTimeout(3500)
  expect(await stepOf(page, name)).toBe(0)
  await expect(station(page).locator('[data-slot=station-job][data-state=done]')).toHaveCount(1)
  await expect(station(page).locator('[data-slot=station-place][data-free=true]')).toHaveCount(1)
  await station(page).screenshot({ path: `${outDir}site-station-animation-static-dark-1280.png` })
  expect(errors).toEqual([])
})

for (const theme of themes) {
  test(`station animation fits every width ${theme}`, async ({ page }) => {
    const errors = await openMoving(page, path, name, theme, 390)
    await page.setViewportSize({ width: 390, height: 844 })
    await station(page).scrollIntoViewIfNeeded()
    // Pausing at a set step keeps the capture the same from run to run.
    await waitForStep(page, name, 1)
    await station(page).getByRole('button', { name: 'Pause' }).click()
    await expect(station(page)).toHaveAttribute('data-step', '1')
    // Let the last move finish.
    await page.waitForTimeout(800)
    for (const width of [390, ...widths]) {
      await page.setViewportSize({ width, height: 900 })
      await expectNoPageScroll(page)
      // No label is cut off or leaves its card.
      const clipped = await station(page)
        .locator('[data-slot=station-job] span, [data-slot=station-place] div')
        .evaluateAll((els) =>
          els
            .filter((e) => {
              const box = e.getBoundingClientRect()
              const card = e.closest('[data-slot=station-job], [data-slot=station-place]')!.getBoundingClientRect()
              return e.scrollWidth > e.clientWidth + 1 || box.top < card.top || box.bottom > card.bottom || box.right > card.right
            })
            .map((e) => e.textContent),
        )
      expect(clipped, `${width}px`).toEqual([])
      await station(page).screenshot({ path: `${outDir}site-station-animation-${theme}-${width}.png` })
    }
    expect(errors).toEqual([])
  })
}

test('Stations is at most ten phone screens tall with its blocks closed', async ({ page }) => {
  const errors = await open(page, path, 'dark', 390)
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(page.locator('main details[open]')).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThanOrEqual(10 * 844)
  expect(errors).toEqual([])
})
