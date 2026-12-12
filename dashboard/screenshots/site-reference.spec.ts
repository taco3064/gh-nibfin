import { expect, test, type Page } from '@playwright/test'

import { diagramTests, open, outDir, sectionsOpenWithSummary, themes } from './site-support'

// The Reference group of the website: CLI commands, Extended uses, Privacy
// policy and Support.

// commandIds are the ids of the generated command sections' headings.
async function commandIds(page: Page): Promise<string[]> {
  return page.locator('[data-command] > h2[id]').evaluateAll((hs) => hs.map((h) => h.id))
}

test('the CLI page lists every command on this page', async ({ page }) => {
  for (const theme of themes) {
    let errors = await open(page, 'cli/', theme, 1280)
    const ids = await commandIds(page)
    expect(ids.length).toBeGreaterThan(0)
    const allIds = await page.locator('[id]').evaluateAll((els) => els.map((e) => e.id))
    const desktop = page.locator('.right-sidebar starlight-toc')
    await expect(desktop).toBeVisible()
    let hrefs = await desktop.locator('a[href^="#"]').evaluateAll((as) => as.map((a) => a.getAttribute('href')!.slice(1)))
    // Overview, then each command in the CLI's order, then Troubleshooting.
    expect(hrefs[0]).toBe('_top')
    expect(hrefs.slice(1, 1 + ids.length)).toEqual(ids)
    expect(hrefs[1 + ids.length]).toBe('troubleshooting')
    for (const id of hrefs.slice(1)) expect(allIds).toContain(id)
    await desktop.screenshot({ path: `${outDir}site-cli-toc-${theme}-1280.png` })
    expect(errors).toEqual([])

    errors = await open(page, 'cli/', theme, 375)
    const mobile = page.locator('mobile-starlight-toc')
    await mobile.locator('summary').click()
    hrefs = await mobile.locator('a[href^="#"]').evaluateAll((as) => as.map((a) => a.getAttribute('href')!.slice(1)))
    expect(hrefs.slice(1, 1 + ids.length)).toEqual(ids)
    await expect(mobile.getByRole('link', { name: `gh nibfin ${(await page.locator('[data-command]').first().getAttribute('data-command'))!}`, exact: true })).toBeVisible()
    await page.screenshot({ path: `${outDir}site-cli-toc-${theme}-375.png` })
    expect(errors).toEqual([])
  }
})

// Every CLI section opens with a summary card, and the code tables are folded
// in closed <details>.
test('the CLI sections open with a summary and fold the code tables', async ({ page }) => {
  const errors = await open(page, 'cli/', 'dark', 1280)
  const cli = await sectionsOpenWithSummary(page)
  expect(cli.at(-1)!.id).toBe('troubleshooting')
  for (const s of cli) expect(s, s.id).toEqual({ id: s.id, summary: true })
  const codes = page.locator('.sl-markdown-content details:not([data-slot=details])')
  await expect(codes.locator('> summary')).toHaveText(['Codes from gh nibfin on your host', 'Codes in a pending comment from a Job'])
  for (const d of await page.locator('.sl-markdown-content details').all()) await expect(d).not.toHaveAttribute('open')
  await expect(page.getByText('podman_missing', { exact: true })).toBeHidden()
  expect(errors).toEqual([])
})

test('the CLI page shows its usage and links to anchors that exist', async ({ page }) => {
  const errors = await open(page, 'cli/', 'dark', 1280)
  const cliIds = await page.locator('[id]').evaluateAll((els) => els.map((e) => e.id))
  await expect(page.locator('[data-command="station add"] [data-slot=usage]')).toContainText('gh nibfin station add <claude|codex>')
  const cliLocal = await page.locator('.sl-markdown-content a[href^="#"]').evaluateAll((as) => as.map((a) => a.getAttribute('href')!.slice(1)))
  expect(cliLocal.length).toBeGreaterThan(0)
  for (const id of cliLocal) expect(cliIds).toContain(id)
  expect(errors).toEqual([])
})

test('Support links to the repository Issues', async ({ page }) => {
  const errors = await open(page, 'support/', 'dark', 1280)
  await expect(page.locator('.sl-markdown-content a[href="https://github.com/taco3064/gh-nibfin/issues"]')).toBeVisible()
  expect(errors).toEqual([])
})

// The Extended uses illustration: an error that fixes itself.
diagramTests('extended-uses/', [{ name: 'self-repair', caption: 'Illustration: an error fixes itself', items: 6, first: 'Error in the website', shown: ['LR', 'TB'] }])
