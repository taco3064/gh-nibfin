import { expect, test } from '@playwright/test'

import { open, sectionsOpenWithSummary } from './site-support'

// The Run Nibfin group of the website: the parts of the Setup page about
// stations, the Claude login and connectors, collaborators, hosting, working
// with several people and the Dashboard.

// Every top-level section opens with a summary card, and the advanced detail
// is folded in a closed <details> that the keyboard opens.
test('the Setup sections about running Nibfin open with a summary and fold advanced detail', async ({ page }) => {
  const errors = await open(page, 'setup/', 'dark', 1280)
  const setup = await sectionsOpenWithSummary(page)
  const ids = setup.map((s) => s.id)
  const mine = ['stations', 'the-claude-login-and-connectors', 'collaborators', 'hosting', 'working-with-several-people', 'dashboard']
  expect(ids.filter((id) => mine.includes(id))).toEqual(mine)
  for (const s of setup) expect(s, s.id).toEqual({ id: s.id, summary: true })
  await expect(page.locator('.sl-markdown-content img')).toHaveCount(3)
  const folded = page.locator('.sl-markdown-content details')
  await expect(folded.locator('> summary')).toHaveText(['Example rule in .rulesync/rules/', 'Example settings.json', 'How image updates, upgrade and station remove treat these settings'])
  for (const d of await folded.all()) await expect(d).not.toHaveAttribute('open')
  await expect(page.getByText('"deniedMcpServers": [')).toBeHidden()
  await folded.nth(1).locator('> summary').focus()
  await page.keyboard.press('Enter')
  await expect(folded.nth(1)).toHaveAttribute('open')
  await expect(page.getByText('"deniedMcpServers": [')).toBeVisible()
  expect(errors).toEqual([])
})
