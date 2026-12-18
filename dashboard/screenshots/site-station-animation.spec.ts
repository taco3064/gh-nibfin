import { expect, test, type Page } from '@playwright/test'

import { expectNoPageScroll, open, outDir, themes, widths, type Theme } from './site-support'

// The Stations page's animation: it sits below the station diagram, steps only
// in view, pauses on demand and shows one static frame under reduced motion.

const path = 'setup/stations/'

const animation = (page: Page) => page.locator('figure[data-slot=animation][data-animation=station]')

const stepOf = async (page: Page) => Number(await animation(page).getAttribute('data-step'))

const toTop = (page: Page) => page.evaluate(() => window.scrollTo(0, 0))
const toEnd = (page: Page) => page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))

// openMoving leaves motion on, unlike the other site tests.
async function openMoving(page: Page, theme: Theme, width: number) {
  const errors = await open(page, path, theme, width, undefined, { motion: true })
  await animation(page).scrollIntoViewIfNeeded()
  await expect(animation(page)).toHaveAttribute('data-state', 'playing')
  return errors
}

const waitForStep = (page: Page, step: number) => expect.poll(() => stepOf(page), { timeout: 20_000 }).toBeGreaterThanOrEqual(step)

test('station animation directly follows the station diagram', async ({ page }) => {
  const errors = await open(page, path, 'dark', 1280)
  const diagram = (await page.locator('main figure[data-slot=diagram]').boundingBox())!
  const box = (await animation(page).boundingBox())!
  const gap = box.y - (diagram.y + diagram.height)
  expect(gap).toBeGreaterThanOrEqual(16)
  expect(gap).toBeLessThanOrEqual(32)
  // The text after the two figures keeps the page's space between blocks.
  const after = (await page.locator('.sl-markdown-content > p').nth(1).boundingBox())!
  expect(after.y - (box.y + box.height)).toBeGreaterThanOrEqual(15)
  expect(errors).toEqual([])
})

test('station animation steps in view and stops out of view', async ({ page }) => {
  const errors = await openMoving(page, 'dark', 1280)
  await waitForStep(page, 2)
  await toEnd(page)
  await expect(animation(page)).toHaveAttribute('data-state', 'offscreen')
  const stopped = await stepOf(page)
  await page.waitForTimeout(3500)
  expect(await stepOf(page)).toBe(stopped)
  await animation(page).scrollIntoViewIfNeeded()
  await expect(animation(page)).toHaveAttribute('data-state', 'playing')
  await waitForStep(page, stopped + 1)
  expect(errors).toEqual([])
})

test('station animation pauses and plays', async ({ page }) => {
  const errors = await openMoving(page, 'light', 1280)
  const button = animation(page).getByRole('button')
  await expect(button).toHaveText('Pause')
  await button.click()
  await expect(animation(page)).toHaveAttribute('data-state', 'paused')
  await expect(button).toHaveText('Play')
  const paused = await stepOf(page)
  // The pause outlasts scrolling away and back.
  await toTop(page)
  await toEnd(page)
  await animation(page).scrollIntoViewIfNeeded()
  await page.waitForTimeout(3500)
  expect(await stepOf(page)).toBe(paused)
  await button.click()
  await waitForStep(page, paused + 1)
  expect(errors).toEqual([])
})

test('station animation holds its static frame under reduced motion', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const errors = await open(page, path, 'dark', 1280, undefined, { motion: true })
  await animation(page).scrollIntoViewIfNeeded()
  // The island is hydrated, so the missing button is not just a missing script.
  await expect(page.locator('astro-island:has(figure[data-animation=station])')).not.toHaveAttribute('ssr')
  await expect(animation(page)).toHaveAttribute('data-state', 'static')
  await expect(animation(page).getByRole('button')).toHaveCount(0)
  await page.waitForTimeout(3500)
  expect(await stepOf(page)).toBe(0)
  await expect(animation(page).locator('[data-slot=station-job][data-state=done]')).toHaveCount(1)
  await expect(animation(page).locator('[data-slot=station-place][data-free=true]')).toHaveCount(1)
  await animation(page).screenshot({ path: `${outDir}site-station-animation-static-dark-1280.png` })
  expect(errors).toEqual([])
})

for (const theme of themes) {
  test(`station animation fits every width ${theme}`, async ({ page }) => {
    const errors = await openMoving(page, theme, 390)
    await page.setViewportSize({ width: 390, height: 844 })
    await animation(page).scrollIntoViewIfNeeded()
    // Pausing at a set step keeps the capture the same from run to run.
    await waitForStep(page, 1)
    await animation(page).getByRole('button', { name: 'Pause' }).click()
    await expect(animation(page)).toHaveAttribute('data-step', '1')
    // Let the last move finish.
    await page.waitForTimeout(800)
    for (const width of [390, ...widths]) {
      await page.setViewportSize({ width, height: 900 })
      await expectNoPageScroll(page)
      // No label is cut off or leaves its card.
      const clipped = await animation(page)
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
      await animation(page).screenshot({ path: `${outDir}site-station-animation-${theme}-${width}.png` })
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
