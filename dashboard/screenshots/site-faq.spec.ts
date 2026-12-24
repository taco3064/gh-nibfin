import { expect, test } from '@playwright/test'

import { expectNoPageScroll, open, themes } from './site-support'

// The FAQ page of the website's reference group. The site-wide checks already
// screenshot it at every width.

// The questions, by the word each heading starts with.
const questions = ['Consent', 'Approval', 'Claude usage', 'Failures', 'Pausing and stopping', 'Shutdown', 'Platforms', 'Private repositories', 'Languages', 'Code and data', 'AI', 'Permissions', 'Price']

test('the FAQ answers every question with a link', async ({ page }) => {
  for (const theme of themes) {
    const errors = await open(page, 'faq/', theme, 1280)
    const headings = page.locator('.sl-markdown-content h2')
    await expect(headings).toHaveText(questions.map((q) => new RegExp(`^${q}:`)))
    // An answer is everything between its heading and the next one.
    const links = await headings.evaluateAll((hs) =>
      hs.map((h) => {
        let count = 0
        for (let el = (h.closest('.sl-heading-wrapper') ?? h).nextElementSibling; el && !el.matches('h2, .sl-heading-wrapper'); el = el.nextElementSibling) {
          count += el.querySelectorAll('a[href]').length
        }
        return count
      }),
    )
    links.forEach((count, i) => expect(count, `${questions[i]}: links in the answer`).toBeGreaterThan(0))
    expect(errors).toEqual([])
  }
})

test('the FAQ fits ten phone screens without sideways scroll', async ({ page }) => {
  for (const theme of themes) {
    const errors = await open(page, 'faq/', theme, 390)
    await page.setViewportSize({ width: 390, height: 844 })
    expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThanOrEqual(10 * 844)
    await expectNoPageScroll(page)
    expect(errors).toEqual([])
  }
})
