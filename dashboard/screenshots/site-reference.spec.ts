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
  await expect(codes.locator('> summary')).toHaveText(['Codes from gh nibfin on your host', 'Job results that are not failures', 'Codes in a pending comment from a Job'])
  for (const d of await page.locator('.sl-markdown-content details').all()) await expect(d).not.toHaveAttribute('open')
  await expect(page.getByText('podman_missing', { exact: true })).toBeHidden()
  expect(errors).toEqual([])
})

test('the CLI page shows its usage and links to anchors that exist', async ({ page }) => {
  const errors = await open(page, 'cli/', 'dark', 1280)
  const cliIds = await page.locator('[id]').evaluateAll((els) => els.map((e) => e.id))
  await expect(page.locator('[data-command="station add"] [data-slot=usage]')).toContainText('gh nibfin station add <claude>')
  const cliLocal = await page.locator('.sl-markdown-content a[href^="#"]').evaluateAll((as) => as.map((a) => a.getAttribute('href')!.slice(1)))
  expect(cliLocal.length).toBeGreaterThan(0)
  for (const id of cliLocal) expect(cliIds).toContain(id)
  expect(errors).toEqual([])
})

test('Support links to the repository Issues and the support email', async ({ page }) => {
  const errors = await open(page, 'support/', 'dark', 1280)
  await expect(page.locator('.sl-markdown-content a[href="https://github.com/taco3064/gh-nibfin/issues"]')).toBeVisible()
  await expect(page.locator('.sl-markdown-content a[href="mailto:support@nibfin.com"]')).toBeVisible()
  expect(errors).toEqual([])
})

// The Extended uses illustration: an error that fixes itself.
diagramTests('extended-uses/', [{ name: 'self-repair', caption: 'Illustration: an error fixes itself', items: 6, first: 'Error in the website', shown: ['LR', 'TB'] }], async (page) => {
  await page.locator('main details:has([data-diagram="self-repair"]) > summary').click()
})

// The CLI page opens with one paragraph and no heading, so the generated
// reference follows it directly.
test('the CLI intro is one paragraph and Troubleshooting answers with tables and steps', async ({ page }) => {
  const errors = await open(page, 'cli/', 'dark', 1280)
  const intro = await page.locator('.sl-markdown-content').evaluate((el) => {
    const out: string[] = []
    for (const child of Array.from(el.children)) {
      if (child.hasAttribute('data-command') || child.querySelector('[data-command]')) break
      out.push(child.tagName)
    }
    return out
  })
  expect(intro.filter((t) => t === 'P')).toHaveLength(1)
  expect(intro.filter((t) => /^H[1-6]$/.test(t))).toEqual([])

  const answering = page.locator('#answering-pending')
  const pendingBlock = await answering.evaluate((h) => {
    let n = h.parentElement?.nextElementSibling ?? h.nextElementSibling
    const tags: string[] = []
    while (n && !/^H[1-6]$/.test(n.tagName) && !n.classList.contains('sl-heading-wrapper')) {
      tags.push(n.tagName, ...Array.from(n.querySelectorAll('table, ol')).map((e) => e.tagName))
      n = n.nextElementSibling
    }
    return tags
  })
  expect(pendingBlock).toContain('TABLE')
  expect(pendingBlock).toContain('OL')

  const offline = await page.locator('#an-offline-station').evaluate((h) => {
    let n = h.parentElement?.nextElementSibling ?? h.nextElementSibling
    const found = { table: false, link: false }
    while (n && !/^H[1-6]$/.test(n.tagName) && !n.classList.contains('sl-heading-wrapper')) {
      if (n.tagName === 'TABLE' || n.querySelector('table')) found.table = true
      if (n.querySelector('a[href$="setup/stations/#offline-stations"]')) found.link = true
      n = n.nextElementSibling
    }
    return found
  })
  expect(offline).toEqual({ table: true, link: true })
  expect(errors).toEqual([])
})

test('Extended uses leads with eight function cards and folds the field table', async ({ page }) => {
  const errors = await open(page, 'extended-uses/', 'dark', 1280)
  for (const id of ['verification-notice', 'failure-filing', 'error-self-repair', 'codeql-alerts', 'dependency-vulnerabilities', 'dependency-updates', 'language-security-updates', 'language-version-upgrades']) {
    await expect(page.locator(`.sl-markdown-content article.card a[href="#${id}"]`)).toHaveCount(1)
  }
  await expect(page.locator('.sl-markdown-content a[href="#specification-sync"]')).toHaveCount(0)
  await expect(page.locator('#the-list-format-version-2')).toBeVisible()
  await expect(page.locator('#what-is-written')).toBeVisible()
  const fields = page.locator('.sl-markdown-content details', { has: page.locator('table td code', { hasText: /^version$/ }) })
  await expect(fields).toHaveCount(1)
  await expect(fields).not.toHaveAttribute('open')
  await fields.locator('> summary').focus()
  await page.keyboard.press('Enter')
  await expect(fields).toHaveAttribute('open')
  await expect(fields.locator('table')).toBeVisible()
  await expect(page.locator('main figure[data-slot=diagram][data-diagram="self-repair"]')).toHaveCount(1)
  expect(errors).toEqual([])
})

test('Privacy describes what Nibfin Plus keeps and shows its last-updated date', async ({ page }) => {
  const errors = await open(page, 'privacy/', 'dark', 1280)
  await expect(page.locator('#what-nibfin-plus-keeps')).toBeVisible()
  await expect(page.locator('.sl-markdown-content li', { hasText: /Uninstall Nibfin Plus/ })).toHaveCount(1)
  await expect(page.locator('.sl-markdown-content li', { hasText: /Revoke your Notion connection/ })).toHaveCount(0)
  const updated = page.getByText('Last updated').first()
  await expect(updated).toBeVisible()
  const datetime = await updated.locator('time').getAttribute('datetime')
  expect(datetime).toMatch(/^\d{4}-\d{2}-\d{2}$/)
  expect(Number.isNaN(Date.parse(datetime!))).toBe(false)
  expect(errors).toEqual([])
})

test('Privacy and Support do not define a station and link to Stations', async ({ page }) => {
  for (const path of ['privacy/', 'support/']) {
    const errors = await open(page, path, 'dark', 1280)
    await expect(page.getByText('A station is installed')).toHaveCount(0)
    await expect(page.locator('.sl-markdown-content a[href$="setup/stations/"]').first()).toBeVisible()
    expect(errors).toEqual([])
  }
})
