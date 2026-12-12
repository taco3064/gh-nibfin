import { expect, test } from '@playwright/test'

import { measureDiagram } from './diagram-fit'
import { diagramTests, expectNoPageScroll, open, outDir, themes, widths } from './site-support'

// The How it works group of the website: its diagrams, the label rows, the
// "Read as text" disclosures and their keyboard use.

// The stage swimlane is too wide for a drawing at 80% and shows the stacked
// layout at the site's widths; the architecture fits top to bottom where the
// content column is wide enough and is stacked elsewhere. The label states show
// their own rows.
diagramTests('how-it-works/', [
  { name: 'stages', caption: 'The stages, by role', items: 8, first: 'Split into Issues', shown: ['stacked'] },
  { name: 'labels', caption: 'Label states, checked in order', items: 32, first: 'The Issue is closed. Lane: Checks, in order. Leads to closed (yes)', shown: ['rows'] },
  { name: 'architecture', caption: 'Where Nibfin runs', items: 10, first: 'gh nibfin: setup, station add, init', shown: ['TB', 'stacked'] },
])

// The label states read one check per row (#476): at 1280 px the rows are at
// most about half the 2,533 px the top-to-bottom drawing took, and shorter at
// 1920 px, in both themes.
for (const theme of themes) {
  test(`label states rows are compact ${theme}`, async ({ page }) => {
    const heights: number[] = []
    for (const [width, most] of [
      [1280, 1270],
      [1920, 1270],
    ] as const) {
      const errors = await open(page, 'how-it-works/', theme, width)
      const figure = page.locator('figure[data-slot=diagram]', { has: page.getByText('Label states, checked in order', { exact: true }) })
      const fit = await measureDiagram(figure)
      expect(fit.shown).toEqual(['rows'])
      expect(fit.height, `label states ${width}px ${theme} height`).toBeLessThanOrEqual(most)
      heights.push(fit.height!)
      expect(errors).toEqual([])
    }
    expect(heights[1]).toBeLessThanOrEqual(heights[0])
  })
}

// The architecture figure sits under its heading.
test('how-it-works architecture diagram sits under its heading', async ({ page }) => {
  const errors = await open(page, 'how-it-works/', 'dark', 1280)
  await expect(page.getByRole('heading', { name: 'Architecture', exact: true })).toBeVisible()
  const figure = page.locator('main [data-slot=diagram]').filter({ hasText: 'Where Nibfin runs' })
  await expect(figure).toHaveCount(1)
  const below = await figure.evaluate((f) => {
    const h = document.getElementById('architecture')
    return h !== null && Boolean(h.compareDocumentPosition(f) & Node.DOCUMENT_POSITION_FOLLOWING)
  })
  expect(below).toBe(true)
  expect(errors).toEqual([])
})

// How it works folds the prose that repeats its three diagrams into closed
// "Read as text" disclosures (#477); the headings stay outside them, so every
// section anchor still exists.
const howItWorksAnchors = ['the-stages', 'the-verification-line', 'traditional-mode', 'labels-and-states', 'pending-and-pause', 'architecture', 'security']

for (const theme of themes) {
  test(`how-it-works text disclosures ${theme}`, async ({ page }) => {
    for (const width of widths) {
      const errors = await open(page, 'how-it-works/', theme, width)
      const disclosures = page.locator('.sl-markdown-content details')
      await expect(disclosures).toHaveCount(3)
      await expect(disclosures.locator('> summary')).toHaveText(['Read as text', 'Read as text', 'Read as text'])
      for (const d of await disclosures.all()) await expect(d).not.toHaveAttribute('open')
      await expect(disclosures.locator('h2, h3')).toHaveCount(0)
      for (const id of howItWorksAnchors) await expect(page.locator(`.sl-markdown-content h2#${id}`)).toHaveCount(1)
      await expect(page.getByText('Approved requirements are split into ordered Issues')).toBeHidden()
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-how-it-works-closed-${theme}-${width}.png`, fullPage: true })
      for (const summary of await disclosures.locator('> summary').all()) await summary.click()
      for (const d of await disclosures.all()) await expect(d).toHaveAttribute('open')
      await expect(disclosures.nth(0).locator('ol > li')).toHaveCount(5)
      await expect(disclosures.nth(2).locator('ul > li')).toHaveCount(7)
      await expect(page.getByText('Approved requirements are split into ordered Issues')).toBeVisible()
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-how-it-works-open-${theme}-${width}.png`, fullPage: true })
      expect(errors).toEqual([])
    }
  })
}

test('keyboard opens a How it works text disclosure', async ({ page }) => {
  for (const theme of themes) {
    const errors = await open(page, 'how-it-works/', theme, 1280)
    const summary = page.locator('.sl-markdown-content details > summary').first()
    await summary.focus()
    await page.keyboard.press('Enter')
    await expect(page.locator('.sl-markdown-content details').first()).toHaveAttribute('open')
    await expect(summary).toBeFocused()
    const box = (await summary.boundingBox())!
    await page.screenshot({
      path: `${outDir}site-how-it-works-summary-focus-${theme}-1280.png`,
      clip: { x: box.x - 16, y: box.y - 16, width: box.width + 32, height: box.height + 120 },
    })
    expect(errors).toEqual([])
  }
})
