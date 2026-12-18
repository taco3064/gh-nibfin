import { expect, test, type Page } from '@playwright/test'

import { animation, openMoving, stepOf, waitForStep } from './animation-support'
import { expectNoPageScroll, open, outDir, themes, widths } from './site-support'

// The animation on Verification: it opens "How the line runs", steps only in
// view, pauses on demand, keeps one height and shows the finished rounds under
// reduced motion.

const path = 'how-it-works/verification/'
const name = 'verification'
// The step the server renders: the finished board.
const STILL = 12

const board = (page: Page) => animation(page, name)
const height = async (page: Page) => (await board(page).boundingBox())!.height

test('verification animation comes before the event table', async ({ page }) => {
  const errors = await open(page, path, 'dark', 1280)
  await expect(board(page)).toHaveCount(1)
  const placed = await board(page).evaluate((figure) => {
    const follows = (a: Node, b: Node) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING)
    const heading = document.querySelector('#how-the-line-runs')!
    const table = [...document.querySelectorAll('.sl-markdown-content table')].find((t) => follows(heading, t))!
    return follows(heading, figure) && follows(figure, table)
  })
  expect(placed).toBe(true)
  expect(errors).toEqual([])
})

test('verification animation steps in view and stops out of view', async ({ page }) => {
  const errors = await openMoving(page, path, name, 'dark', 1280)
  await waitForStep(page, name, STILL + 2)
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
  await expect(board(page)).toHaveAttribute('data-state', 'offscreen')
  const stopped = await stepOf(page, name)
  await page.waitForTimeout(4000)
  expect(await stepOf(page, name)).toBe(stopped)
  await board(page).scrollIntoViewIfNeeded()
  await expect(board(page)).toHaveAttribute('data-state', 'playing')
  await waitForStep(page, name, stopped + 1)
  expect(errors).toEqual([])
})

test('verification animation pauses and plays with the keyboard', async ({ page }) => {
  const errors = await openMoving(page, path, name, 'light', 1280)
  const button = board(page).getByRole('button')
  await expect(button).toHaveText('Pause')
  await button.focus()
  await page.keyboard.press('Enter')
  await expect(board(page)).toHaveAttribute('data-state', 'paused')
  await expect(button).toHaveText('Play')
  const paused = await stepOf(page, name)
  await page.waitForTimeout(4000)
  expect(await stepOf(page, name)).toBe(paused)
  await page.keyboard.press('Space')
  await waitForStep(page, name, paused + 1)
  expect(errors).toEqual([])
})

test('verification animation shows the finished rounds under reduced motion', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const errors = await open(page, path, 'dark', 1280, undefined, { motion: true })
  await board(page).scrollIntoViewIfNeeded()
  // The island is hydrated, so the missing button is not just a missing script.
  await expect(page.locator('astro-island:has(figure[data-animation=verification])')).not.toHaveAttribute('ssr')
  await expect(board(page)).toHaveAttribute('data-state', 'static')
  await expect(board(page).getByRole('button')).toHaveCount(0)
  await page.waitForTimeout(4000)
  expect(await stepOf(page, name)).toBe(STILL)
  await expect(board(page).locator('[data-round][data-shown=true]')).toHaveCount(3)
  await expect(board(page).locator('[data-status=interrupted]')).toHaveCount(1)
  await expect(board(page).locator('[data-status=skipped]')).toHaveCount(1)
  await expect(board(page).locator('[data-slot=verify-status]')).toBeVisible()
  expect(errors).toEqual([])
})

for (const theme of themes) {
  test(`verification animation keeps its height and fits every width ${theme}`, async ({ page }) => {
    test.setTimeout(90_000)
    const errors = await openMoving(page, path, name, theme, 390)
    await page.setViewportSize({ width: 390, height: 844 })
    await board(page).scrollIntoViewIfNeeded()
    // The first step after the finished board has only the first round.
    await waitForStep(page, name, STILL + 1)
    const full = await height(page)
    expect(full).toBeLessThanOrEqual(420)
    // The finished board of the next loop, paused so each capture is the same.
    await waitForStep(page, name, STILL + 10)
    await board(page).getByRole('button', { name: 'Pause' }).click()
    await expect(board(page).locator('[data-round][data-shown=true]')).toHaveCount(3)
    expect(await height(page)).toBe(full)
    // Let the last fade finish.
    await page.waitForTimeout(800)
    for (const width of [390, ...widths]) {
      await page.setViewportSize({ width, height: 900 })
      await expectNoPageScroll(page)
      const clipped = await board(page)
        .locator('[data-round], [data-round] p, [data-round] span, [data-stage]')
        .evaluateAll((els) =>
          els
            .filter((e) => {
              const box = e.getBoundingClientRect()
              const frame = e.closest('figure')!.getBoundingClientRect()
              return e.scrollWidth > e.clientWidth + 1 && e.clientWidth > 0 ? true : box.left < frame.left - 1 || box.right > frame.right + 1 || box.bottom > frame.bottom + 1
            })
            .map((e) => e.textContent),
        )
      expect(clipped, `${width}px`).toEqual([])
      await board(page).screenshot({ path: `${outDir}site-verification-animation-${theme}-${width}.png` })
    }
    expect(errors).toEqual([])
  })
}
