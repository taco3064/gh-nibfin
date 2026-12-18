import { expect, test, type Page } from '@playwright/test'

import { animation, openMoving, stepOf, waitForStep } from './animation-support'
import { expectNoPageScroll, open, outDir, themes, widths } from './site-support'

// The animation on Plan work in a chat: it follows the opening paragraph, steps
// only in view, pauses on demand, keeps one height and shows the finished chat
// under reduced motion.

const path = 'mcp/plan-work/'
const name = 'plan-chat'
// The step the server renders: the finished chat.
const STILL = 8

const chat = (page: Page) => animation(page, name)
const height = async (page: Page) => (await chat(page).boundingBox())!.height

test('plan chat animation comes before the first section', async ({ page }) => {
  const errors = await open(page, path, 'dark', 1280)
  await expect(chat(page)).toHaveCount(1)
  const before = await chat(page).evaluate(
    (figure) => !!(figure.compareDocumentPosition(document.querySelector('.sl-markdown-content h2')!) & Node.DOCUMENT_POSITION_FOLLOWING),
  )
  expect(before).toBe(true)
  expect(errors).toEqual([])
})

test('plan chat animation steps in view and stops out of view', async ({ page }) => {
  const errors = await openMoving(page, path, name, 'dark', 1280)
  await waitForStep(page, name, STILL + 2)
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
  await expect(chat(page)).toHaveAttribute('data-state', 'offscreen')
  const stopped = await stepOf(page, name)
  await page.waitForTimeout(4000)
  expect(await stepOf(page, name)).toBe(stopped)
  await chat(page).scrollIntoViewIfNeeded()
  await expect(chat(page)).toHaveAttribute('data-state', 'playing')
  await waitForStep(page, name, stopped + 1)
  expect(errors).toEqual([])
})

test('plan chat animation pauses and plays with the keyboard', async ({ page }) => {
  const errors = await openMoving(page, path, name, 'light', 1280)
  const button = chat(page).getByRole('button')
  await expect(button).toHaveText('Pause')
  await button.focus()
  await page.keyboard.press('Enter')
  await expect(chat(page)).toHaveAttribute('data-state', 'paused')
  await expect(button).toHaveText('Play')
  const paused = await stepOf(page, name)
  await page.waitForTimeout(4000)
  expect(await stepOf(page, name)).toBe(paused)
  await page.keyboard.press('Space')
  await waitForStep(page, name, paused + 1)
  expect(errors).toEqual([])
})

test('plan chat animation shows the finished chat under reduced motion', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const errors = await open(page, path, 'dark', 1280, undefined, { motion: true })
  await chat(page).scrollIntoViewIfNeeded()
  // The island is hydrated, so the missing button is not just a missing script.
  await expect(page.locator('astro-island:has(figure[data-animation=plan-chat])')).not.toHaveAttribute('ssr')
  await expect(chat(page)).toHaveAttribute('data-state', 'static')
  await expect(chat(page).getByRole('button')).toHaveCount(0)
  await page.waitForTimeout(4000)
  expect(await stepOf(page, name)).toBe(STILL)
  await expect(chat(page).locator('[data-part][data-shown=true]')).toHaveCount(4)
  expect(errors).toEqual([])
})

for (const theme of themes) {
  test(`plan chat animation keeps its height and fits every width ${theme}`, async ({ page }) => {
    test.setTimeout(60_000)
    const errors = await openMoving(page, path, name, theme, 390)
    await page.setViewportSize({ width: 390, height: 844 })
    await chat(page).scrollIntoViewIfNeeded()
    // The first step after the finished chat has only the first request.
    await waitForStep(page, name, STILL + 1)
    const full = await height(page)
    expect(full).toBeLessThanOrEqual(520)
    // The finished chat of the next round, paused so each capture is the same.
    await waitForStep(page, name, STILL + 6)
    await chat(page).getByRole('button', { name: 'Pause' }).click()
    await expect(chat(page).locator('[data-part][data-shown=true]')).toHaveCount(4)
    expect(await height(page)).toBe(full)
    // Let the last fade finish.
    await page.waitForTimeout(800)
    for (const width of [390, ...widths]) {
      await page.setViewportSize({ width, height: 900 })
      await expectNoPageScroll(page)
      const clipped = await chat(page)
        .locator('[data-slot=chat-message], [data-slot=scene-card], [data-slot=scene-card] p, [data-slot=publish]')
        .evaluateAll((els) =>
          els
            .filter((e) => {
              const box = e.getBoundingClientRect()
              const frame = e.closest('figure')!.getBoundingClientRect()
              // A pressed button is drawn smaller, never cut.
              return e.scrollWidth > e.clientWidth + 1 || box.left < frame.left - 1 || box.right > frame.right + 1 || box.bottom > frame.bottom + 1
            })
            .map((e) => e.textContent),
        )
      expect(clipped, `${width}px`).toEqual([])
      await chat(page).screenshot({ path: `${outDir}site-plan-chat-animation-${theme}-${width}.png` })
    }
    expect(errors).toEqual([])
  })
}
