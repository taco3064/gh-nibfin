import { expect, test } from '@playwright/test'

import { connectorDirectoryUrl, marketplaceUrl, pluginDirectoryUrl } from '../src/app/lib/store-links'
import { diagramTests, expectNoPageScroll, open, outDir, themes } from './site-support'

// The Use with Claude group of the website: its two diagrams, the parent page's
// cards and capability table, the collapsed relay details on Connect, the
// sentences to type and the tool list on Tools, the sidebar order, the phone
// height of Plan work and Tools, and the Proposals privacy link to the Privacy
// page. site.spec.ts already screenshots and link-checks each page at every
// width and theme.
const phone = { width: 390, height: 844 }

diagramTests('mcp/connect/', [{ name: 'claude-routes', caption: 'How Claude reaches Nibfin', items: 6, first: 'Claude Code plugin', shown: ['LR', 'TB', 'stacked'] }])
diagramTests('mcp/grow-your-helper/', [{ name: 'grow-helper', caption: 'From an empty account to the first delivered Issue', items: 8, first: 'Create a repository', shown: ['LR', 'TB', 'stacked'] }])
diagramTests('mcp/plan-work/', [{ name: 'chat-plan', caption: 'Plan and publish in a chat', items: 6, first: 'Discuss', shown: ['LR', 'TB', 'stacked'] }])

test('what to say covers every listed tool and each tool group links to its block', async ({ page }) => {
  const errors = await open(page, 'mcp/tools/', 'dark', 1280)
  const said = await page.locator('main details.fold tbody td:nth-child(2) code').allTextContents()
  // The table that follows the All tools heading.
  const rows = page.locator('main .sl-heading-wrapper:has(> #all-tools) ~ table tbody tr')
  const listed = await rows.locator('td:nth-child(2) > code').allTextContents()
  expect(listed.length).toBeGreaterThan(0)
  expect(listed).toContain('next_steps')
  await expect(page.locator('main details.fold#say-guidance')).toHaveCount(1)
  expect(listed.filter((tool) => !said.includes(tool))).toEqual([])
  const groups = await rows.locator('td:first-child').all()
  expect(groups.length).toBeGreaterThan(0)
  for (const cell of groups) {
    const group = (await cell.innerText()).trim()
    await expect(cell.getByRole('link')).toHaveAttribute('href', `#say-${group.toLowerCase()}`)
    await expect(page.locator(`main details.fold#say-${group.toLowerCase()} > summary`)).toHaveText(group)
  }
  expect(errors).toEqual([])
})

test('the parent page opens with what the reader can do from Claude', async ({ page }) => {
  const errors = await open(page, 'mcp/', 'dark', 1280)
  const lead = page.locator('.sl-markdown-content > p').first()
  await expect(lead).toContainText('From Claude, you can set up Nibfin')
  await expect(lead).toContainText('GitHub account')
  await expect(lead).not.toContainText('gh nibfin')
  await expect(lead).not.toContainText('Dashboard')
  expect(errors).toEqual([])
})

test('connecting an existing repository is not listed as a plugin task', async ({ page }) => {
  const errors = await open(page, 'mcp/tools/', 'dark', 1280)
  const row = page.locator('main details.fold tbody tr', { hasText: '/nibfin:start-project' })
  await expect(row).not.toContainText('Connect this repository')
  await expect(row.locator('a[href="#say-account"]')).toContainText('Set up Nibfin in OWNER/REPO')
  expect(errors).toEqual([])
})

test('grow your helper says the Proposal can be written later', async ({ page }) => {
  const errors = await open(page, 'mcp/grow-your-helper/', 'dark', 1280)
  await expect(page.locator('.sl-markdown-content > ol > li', { hasText: 'Write a Proposal.' })).toContainText('now or later')
  expect(errors).toEqual([])
})

test('the sidebar lists the five subpages in order', async ({ page }) => {
  const errors = await open(page, 'mcp/tools/', 'dark', 1280)
  const group = page.locator('nav.sidebar details', { has: page.locator('> summary', { hasText: 'Use with Claude' }) })
  await expect(group.locator('a')).toHaveText(['Use with Claude', 'Connect', 'Plan work in a chat', 'Grow your helper', 'Tools', 'Proposals'])
  expect(errors).toEqual([])
})

for (const theme of themes) {
  test(`plan work and tools fit ten phone screens ${theme}`, async ({ page }) => {
    for (const name of ['plan-work', 'tools']) {
      const errors = await open(page, `mcp/${name}/`, theme, phone.width)
      await page.setViewportSize(phone)
      await expect(page.locator('main details[open]')).toHaveCount(0)
      const height = await page.evaluate(() => document.documentElement.scrollHeight)
      expect(height, name).toBeLessThanOrEqual(10 * phone.height)
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-mcp-${name}-phone-${theme}.png`, fullPage: true })
      expect(errors).toEqual([])
    }
  })

  test(`a tools block opens by keyboard ${theme}`, async ({ page }) => {
    const errors = await open(page, 'mcp/tools/', theme, phone.width)
    const block = page.locator('main details#say-views')
    await expect(block).not.toHaveAttribute('open')
    await block.locator('> summary').focus()
    await page.keyboard.press('Enter')
    await expect(block).toHaveAttribute('open', '')
    await expect(block.getByText('Anything waiting for me?')).toBeVisible()
    await expectNoPageScroll(page)
    expect(errors).toEqual([])
  })

  test(`parent page shows the clients, the table and the child links ${theme}`, async ({ page }) => {
    for (const width of [375, 1280]) {
      const errors = await open(page, 'mcp/', theme, width)
      const main = page.locator('main')
      await expect(main.getByText('Claude connector', { exact: true })).toBeVisible()
      await expect(main.getByText('Claude Code plugin', { exact: true }).first()).toBeVisible()
      await expect(main.locator('#what-each-client-can-do')).toHaveCount(1)
      for (const href of ['connect/', 'plan-work/', 'grow-your-helper/', 'tools/', 'proposals/']) await expect(main.locator(`a[href$="${href}"]`).first()).toBeVisible()
      await expect(main.locator('a[href$="tools/#what-to-say"]')).toBeVisible()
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

  test(`connect links both directories and starts the plugin fallback closed ${theme}`, async ({ page }) => {
    for (const width of [375, 1280]) {
      const errors = await open(page, 'mcp/connect/', theme, width)
      for (const url of [connectorDirectoryUrl, pluginDirectoryUrl]) await expect(page.locator(`main a[href="${url}"]`)).toBeVisible()
      await expect(page.locator(`main a[href="${marketplaceUrl}"]`)).toHaveCount(0)
      const fallback = page.locator('main details', { hasText: '/plugin install nibfin@nibfin' })
      await expect(fallback).toHaveCount(1)
      await expect(fallback).not.toHaveAttribute('open', '')
      await expect(page.locator('main')).not.toContainText(/custom connector/i)
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-connect-listings-${theme}-${width}.png`, fullPage: true })
      expect(errors).toEqual([])
    }
  })

  test(`proposals privacy points to the Security section and on to the Privacy page ${theme}`, async ({ page }) => {
    const errors = await open(page, 'mcp/proposals/', theme, 768)
    const section = page.locator('main #privacy-of-a-proposal-in-the-worker')
    await expect(section).toHaveCount(1)
    await expect(page.locator('main a[href$="how-it-works/security/#your-proposal-is-private"]')).toHaveCount(1)
    await page.locator('main a[href$="how-it-works/security/#your-proposal-is-private"]').click()
    await expect(page.locator('main #your-proposal-is-private')).toHaveCount(1)
    const link = page.locator('main a[href$="/privacy/#proposals"]')
    await expect(link).toHaveCount(1)
    await link.click()
    await expect(page.locator('main #proposals')).toHaveCount(1)
    await expect(page.locator('main')).toContainText('Editing needs write permission')
    await expect(page.locator('main')).toContainText('admin permission')
    expect(errors).toEqual([])
  })
}
