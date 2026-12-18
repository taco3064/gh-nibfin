import { expect, test } from '@playwright/test'

import { marketplaceUrl, pluginDirectoryUrl } from '../src/app/lib/store-links'
import { diagramTests, expectNoPageScroll, open, outDir, themes } from './site-support'

// The Use with Claude group of the website: its two diagrams, the parent page's
// cards and capability table, the collapsed relay details on Connect, the
// sentences to type on Plan work, and the Proposals privacy link to the Privacy
// page. site.spec.ts already screenshots
// and link-checks each page at every width and theme.
diagramTests('mcp/connect/', [{ name: 'claude-routes', caption: 'How Claude reaches Nibfin', items: 6, first: 'Claude Code plugin', shown: ['LR', 'TB', 'stacked'] }])
diagramTests('mcp/plan-work/', [{ name: 'chat-plan', caption: 'Plan and publish in a chat', items: 6, first: 'Discuss', shown: ['LR', 'TB', 'stacked'] }])

test('what to say covers every listed tool and each tool group links to its rows', async ({ page }) => {
  const errors = await open(page, 'mcp/plan-work/', 'dark', 1280)
  // The table that follows a section heading, before the next section.
  const rows = (id: string) => page.locator(`main .sl-heading-wrapper:has(> #${id}) ~ table`).first().locator('tbody tr')
  const said = await rows('what-to-say').locator('td:nth-child(3) code').allTextContents()
  const listed = await rows('tools').locator('td:nth-child(2) > code').allTextContents()
  expect(listed.length).toBeGreaterThan(0)
  expect(listed.filter((tool) => !said.includes(tool))).toEqual([])
  const groups = await rows('tools').locator('td:first-child').all()
  expect(groups.length).toBeGreaterThan(0)
  for (const cell of groups) {
    const group = (await cell.innerText()).trim()
    await expect(cell.getByRole('link')).toHaveAttribute('href', `#say-${group.toLowerCase()}`)
    await expect(rows('what-to-say').locator(`td:first-child:has(#say-${group.toLowerCase()})`)).toHaveText(group)
  }
  expect(errors).toEqual([])
})

for (const theme of themes) {
  test(`parent page shows the clients, the table and the child links ${theme}`, async ({ page }) => {
    for (const width of [375, 1280]) {
      const errors = await open(page, 'mcp/', theme, width)
      const main = page.locator('main')
      await expect(main.getByText('Claude connector', { exact: true })).toBeVisible()
      await expect(main.getByText('Claude Code plugin', { exact: true }).first()).toBeVisible()
      await expect(main.locator('#what-each-client-can-do')).toHaveCount(1)
      for (const href of ['connect/', 'plan-work/', 'proposals/']) await expect(main.locator(`a[href$="${href}"]`).first()).toBeVisible()
      await expect(main.locator('a[href$="plan-work/#what-to-say"]')).toBeVisible()
      await expectNoPageScroll(page)
      expect(errors).toEqual([])
    }
  })

  test(`connect relay details are closed and open by keyboard ${theme}`, async ({ page }) => {
    const errors = await open(page, 'mcp/connect/', theme, 1280)
    const details = page.locator('main details', { has: page.getByText('How the relay runs a command') })
    await expect(details).toHaveCount(1)
    await expect(details).not.toHaveAttribute('open', '')
    await expect(details.locator('#station-commands-from-mcp')).toHaveCount(0)
    await expect(page.locator('main #station-commands-from-mcp')).toHaveCount(1)
    await details.locator('summary').focus()
    await page.keyboard.press('Enter')
    await expect(details).toHaveAttribute('open', '')
    await expect(details.getByText('runs only the fixed')).toBeVisible()
    expect(errors).toEqual([])
  })

  test(`connect links both listings and starts the install fallback closed ${theme}`, async ({ page }) => {
    for (const width of [375, 1280]) {
      const errors = await open(page, 'mcp/connect/', theme, width)
      for (const url of [pluginDirectoryUrl, marketplaceUrl]) await expect(page.locator(`main a[href="${url}"]`)).toBeVisible()
      const fallback = page.locator('main details', { hasText: '/plugin install nibfin@nibfin' })
      await expect(fallback).toHaveCount(1)
      await expect(fallback).not.toHaveAttribute('open', '')
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-connect-listings-${theme}-${width}.png`, fullPage: true })
      expect(errors).toEqual([])
    }
  })

  test(`proposals privacy links to the Privacy page ${theme}`, async ({ page }) => {
    const errors = await open(page, 'mcp/proposals/', theme, 768)
    const section = page.locator('main #privacy-of-a-proposal-in-the-worker')
    await expect(section).toHaveCount(1)
    const link = page.locator('main a[href$="/privacy/#proposals"]')
    await expect(link).toHaveCount(1)
    await link.click()
    await expect(page.locator('main #proposals')).toHaveCount(1)
    await expect(page.locator('main')).toContainText('Editing needs write permission')
    await expect(page.locator('main')).toContainText('admin permission')
    expect(errors).toEqual([])
  })
}
