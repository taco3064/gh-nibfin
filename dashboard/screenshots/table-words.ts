import type { Page } from '@playwright/test'

// Shared scan for a table cell that breaks a word across lines. A cell must
// not shrink below its longest word: a table wider than its box scrolls in
// that box instead. On a phone, the website shows a table of three or more
// columns as cards, one per row, so it needs no sideways scroll there.

export interface BrokenWord {
  table: number
  cell: string
  word: string
}

// brokenTableWords returns every word in a table cell of <main> that is laid
// out on more than one line. A word is a run of letters and digits: normal
// line breaking may still wrap at punctuation, but never inside such a run.
export async function brokenTableWords(page: Page): Promise<BrokenWord[]> {
  await page.evaluate(() => {
    for (const d of document.querySelectorAll('details')) d.open = true
  })
  return page.evaluate(() => {
    const found: BrokenWord[] = []
    const tables = [...document.querySelectorAll('main table')]
    tables.forEach((table, index) => {
      for (const cell of table.querySelectorAll('th, td')) {
        if (cell.getClientRects().length === 0) continue
        const walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT)
        for (let node = walker.nextNode(); node; node = walker.nextNode()) {
          const text = node.textContent ?? ''
          for (const m of text.matchAll(/[A-Za-z0-9\u00C0-\u024F]+/g)) {
            const range = document.createRange()
            range.setStart(node, m.index)
            range.setEnd(node, m.index + m[0].length)
            const tops = new Set([...range.getClientRects()].filter((r) => r.width > 0).map((r) => Math.round(r.top)))
            // A glyph row can differ by a pixel or two in mixed fonts; a real
            // line break moves the top by at least a few pixels.
            const lines = [...tops].sort((a, b) => a - b).filter((t, i, all) => i === 0 || t - all[i - 1] > 3)
            if (lines.length > 1) found.push({ table: index, cell: (cell.textContent ?? '').trim().slice(0, 60), word: m[0] })
          }
        }
      }
    })
    return found
  })
}
