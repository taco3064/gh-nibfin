import { expect, test, type Page } from '@playwright/test'

import { unevenRoundedBorders } from './border-scan'
import { expectDiagramFits } from './diagram-fit'
import { measureDiagramLines } from './diagram-lines'
import { brokenTableWords } from './table-words'
import { expectNoPageScroll, open, outDir, sitePages, themes } from './site-support'

// The website on a phone, 390x844, with every collapsible block open: no page
// scrolls sideways, a table of three or more columns shows as one card per
// row, a two-column table stays a table, and every diagram fits with no
// crossing lines or overlapping labels.

async function openPhone(page: Page, path: string, theme: (typeof themes)[number]): Promise<string[]> {
  const errors = await open(page, path, theme, 390)
  await page.setViewportSize({ width: 390, height: 844 })
  await page.evaluate(() => {
    for (const d of document.querySelectorAll('details')) d.open = true
  })
  return errors
}

// tableProblems lists every table of the page that is shown the wrong way for
// its column count, and every table, wrapper or cell wider than its box.
function tableProblems(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const problems: string[] = []
    const display = (el: Element) => getComputedStyle(el).display
    document.querySelectorAll<HTMLTableElement>('main table').forEach((table, index) => {
      const header = [...(table.tHead?.rows[0]?.cells ?? [])].map((c) => c.textContent!.trim())
      const columns = table.rows[0].cells.length
      const what = `table ${index} (${header.join(' | ')})`
      const rows = [...table.tBodies].flatMap((body) => [...body.rows])
      if (columns >= 3) {
        if (table.tHead && display(table.tHead) !== 'none') problems.push(`${what}: the header row shows`)
        for (const row of rows) {
          if (display(row) !== 'block') problems.push(`${what}: a row is not a card`)
          ;[...row.cells].forEach((cell, i) => {
            if (display(cell) !== 'block') problems.push(`${what}: a cell is not on its own line`)
            if ((cell.dataset.label ?? '') !== header[i]) problems.push(`${what}: cell ${i} is labelled "${cell.dataset.label ?? ''}"`)
            if (header[i] && getComputedStyle(cell, '::before').content === 'none') problems.push(`${what}: cell ${i} shows no label`)
          })
        }
      } else {
        for (const row of rows) {
          if ([...row.cells].some((c) => display(c) !== 'table-cell')) problems.push(`${what}: a two-column table is not a table`)
        }
      }
      // A component's table has a wrapper of its own, which could scroll; a
      // Markdown table sits straight in the page's content.
      const outer = table.parentElement!
      const wrapper = outer.matches('.sl-markdown-content') ? [] : [outer]
      for (const el of [...wrapper, table, ...table.querySelectorAll<HTMLElement>('th, td')]) {
        if (el.getClientRects().length === 0) continue
        const box = el.getBoundingClientRect()
        const wider = el.scrollWidth > el.clientWidth && el.clientWidth > 0
        if (wider || box.right > outer.getBoundingClientRect().right + 0.75) {
          problems.push(`${what}: ${el.tagName.toLowerCase()} "${el.textContent!.trim().slice(0, 40)}" is wider than its box`)
        }
      }
    })
    return problems
  })
}

for (const { name, path } of sitePages()) {
  for (const theme of themes) {
    test(`${name} ${theme} on a phone`, async ({ page }) => {
      test.slow()
      const errors = await openPhone(page, path, theme)
      await expectNoPageScroll(page)
      expect(await tableProblems(page), `${name} ${theme}: tables`).toEqual([])
      await page.screenshot({ path: `${outDir}site-phone-${name}-${theme}-390.png`, fullPage: true })
      expect(await unevenRoundedBorders(page), `${name} ${theme}: rounded boxes with uneven borders`).toEqual([])
      expect(await brokenTableWords(page), `${name} ${theme}: table words broken across lines`).toEqual([])
      for (const figure of await page.locator('main figure[data-slot=diagram]').all()) {
        const diagram = await figure.getAttribute('data-diagram')
        const shown = await expectDiagramFits(figure, `${name} ${diagram} 390px ${theme}`)
        expect((await measureDiagramLines(figure)).problems, `${name} ${diagram} 390px ${theme}: lines and labels`).toEqual([])
        if (diagram === 'verification-line') expect(shown).toBe('stacked')
        await figure.screenshot({ path: `${outDir}site-phone-diagram-${diagram}-${theme}-390.png` })
      }
      expect(errors).toEqual([])
    })
  }
}

// The line check reports a crossing, a line through another line's label and
// overlapping labels, and passes lines that only meet.
test('the diagram line check catches crossing lines and covered labels', async ({ page }) => {
  const line = (id: number, d: string) => `<path data-edge="${id}" d="${d}" fill="none" stroke="black"/>`
  const label = (id: number, x: number, y: number) => `<g data-edge-label="${id}"><rect x="${x}" y="${y}" width="40" height="20" fill="none"/><text>l${id}</text></g>`
  const measure = async (content: string) => {
    await page.setContent(`<figure><svg data-direction="TB" width="200" height="200">${content}</svg></figure>`)
    return measureDiagramLines(page.locator('figure'))
  }
  expect(await measure(line(0, 'M10,10 L10,100 L100,100') + line(1, 'M180,10 L180,100 L100,100') + label(0, 30, 40))).toEqual({
    edges: 2,
    problems: [],
  })
  const bad = await measure(
    line(0, 'M10,10 L10,42 Q10,50 18,50 L100,50') + line(1, 'M50,10 L50,100') + label(0, 30, 70) + label(1, 50, 80),
  )
  expect(bad.problems).toEqual(['lines 0 and 1 cross', 'line 1 runs through the label "l0"', 'labels "l0" and "l1" overlap'])
})

// A drawing that shows on a phone has its lines checked.
test('the line check reads the lines of a shown drawing', async ({ page }) => {
  const errors = await openPhone(page, 'how-it-works/', 'dark')
  const figure = page.locator('main figure[data-slot=diagram]:has([data-slot=diagram-drawing] svg:visible)').first()
  expect((await measureDiagramLines(figure)).edges).toBeGreaterThan(0)
  expect(errors).toEqual([])
})
