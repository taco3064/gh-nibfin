import { expect, test, type Page } from '@playwright/test'

import { unevenRoundedBorders } from './border-scan'
import { expectDiagramFits } from './diagram-fit'
import { brokenTableWords } from './table-words'
import { oldAnchors } from '../src/app/old-anchors'
import { expectNoPageScroll, open, outDir, sitePages, themes, widths } from './site-support'

// Site-wide checks of the public website, served from dist-site/ under its base
// path by vite preview: every page at every width and theme, the navigation,
// search, the link and anchor check and the rounded-border scan. Checks that
// belong to one page group are in the site-<group>.spec.ts files. The pages
// come from the docs collection and each page's diagrams from the page's own
// figures, so adding either needs no edit here. The Worker stream is mocked:
// no test reaches the network. Console errors fail the spec.

const pages = sitePages()

// Every page is screenshotted, and each of its diagrams (a figure named by its
// data-diagram attribute) must fit the box it has and is screenshotted too.
for (const { name, path } of pages) {
  for (const theme of themes) {
    test(`${name} ${theme}`, async ({ page }) => {
      // test.slow() multiplies the timeout on every call, so call it once.
      let slowed = false
      for (const width of widths) {
        const errors = await open(page, path, theme, width)
        await expect(page.getByRole('img', { name: 'Nibfin', exact: true }).first()).toBeVisible()
        await expectNoPageScroll(page)
        await page.screenshot({ path: `${outDir}site-${name}-${theme}-${width}.png`, fullPage: true })
        // No rounded box has a one-sided or differently coloured border.
        expect(await unevenRoundedBorders(page), `${name} ${width}px ${theme}: rounded boxes with uneven borders`).toEqual([])
        // No table cell breaks a word across lines. Runs after the screenshot because the scan opens every <details>.
        expect(await brokenTableWords(page), `${name} ${width}px ${theme}: table words broken across lines`).toEqual([])
        const names = await page.locator('main figure[data-slot=diagram]').evaluateAll((figures) => figures.map((f) => f.getAttribute('data-diagram') ?? ''))
        if (names.length > 0 && !slowed) {
          slowed = true
          test.slow()
        }
        for (const diagram of names) expect(diagram, `${name} ${width}px: a diagram has no data-diagram name`).not.toBe('')
        expect(new Set(names).size, `${name} ${width}px: diagram names are unique (${names.join(', ')})`).toBe(names.length)
        for (const diagram of names) {
          const figure = page.locator(`main figure[data-slot=diagram][data-diagram="${diagram}"]`)
          await expect(figure).toBeVisible()
          await expectDiagramFits(figure, `${name} ${diagram} ${width}px ${theme}`)
          await figure.screenshot({ path: `${outDir}site-diagram-${diagram}-${theme}-${width}.png` })
        }
        expect(errors).toEqual([])
      }
    })
  }
}

// "boundaries" appears only in the stages disclosure: no other page text, heading
// or diagram uses it or a word Pagefind stems the same way, so a hit shows that
// the closed <details> text is indexed.
test('search finds text inside a closed stages disclosure', async ({ page }) => {
  const errors = await open(page, './', 'dark', 1280)
  await page.getByRole('button', { name: 'Search' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: 'Search' }).fill('boundaries')
  await expect(dialog.getByRole('link', { name: 'The stages' }).first()).toBeVisible()
  expect(errors).toEqual([])
})

test('keyboard reaches the skip link first', async ({ page }) => {
  const errors = await open(page, './', 'dark', 1280)
  await page.keyboard.press('Tab')
  await expect(page.locator(':focus')).toHaveText('Skip to content')
  expect(errors).toEqual([])
})

// The sidebar's top-level entries in order: Overview, the five collapsed groups
// that each open on their parent page, then the reference group.
const sidebarGroups = [
  { label: 'Get started', parent: 'quick-start/' },
  { label: 'How it works', parent: 'how-it-works/' },
  { label: 'Run Nibfin', parent: 'setup/' },
  { label: 'Use with Claude', parent: 'mcp/' },
  { label: 'In practice', parent: 'in-practice/' },
]
const referencePages = ['cli/', 'extended-uses/', 'faq/', 'changelog/', 'privacy/', 'support/']

// Every page has a link in the navigation (the links of a collapsed group are
// in the DOM but hidden), and the top-level links and group labels are visible.
async function expectNavigationLinks(page: Page, base: string | undefined) {
  const nav = page.getByRole('navigation', { name: 'Main' })
  const hrefs = await nav.locator('a[href]').evaluateAll((as) => as.map((a) => (a as HTMLAnchorElement).href))
  for (const { name, path } of pages) expect(hrefs, `${name}: a link in the navigation`).toContain(new URL(path, base).href)
  const visible = await nav.locator('a[href]').evaluateAll((as) => as.filter((a) => a.checkVisibility()).map((a) => (a as HTMLAnchorElement).href))
  for (const path of ['./', ...referencePages]) expect(visible, `${path}: a visible link in the navigation`).toContain(new URL(path, base).href)
  for (const { label } of sidebarGroups) await expect(nav.locator('summary', { hasText: label }), label).toBeVisible()
}

// The groups on Home, in order, are closed. A keyboard opens one, and its first
// link is its parent page; on a child page its own group is open.
async function expectCollapsedGroups(page: Page, base: string | undefined) {
  const nav = page.getByRole('navigation', { name: 'Main' })
  const top = nav.locator('ul.top-level > li')
  const labels = await top.evaluateAll((items) =>
    items.map((li) => li.querySelector(':scope > details > summary')?.textContent?.trim() ?? li.querySelector(':scope > a')?.textContent?.trim() ?? ''),
  )
  expect(labels.slice(0, 6)).toEqual(['Overview', ...sidebarGroups.map((g) => g.label)])
  expect(await top.nth(6).locator('a').evaluateAll((as) => as.map((a) => (a as HTMLAnchorElement).href))).toEqual(referencePages.map((p) => new URL(p, base).href))
  for (const { label, parent } of sidebarGroups) {
    const group = nav.locator('details', { has: page.locator(':scope > summary', { hasText: label }) }).first()
    await expect(group, `${label} is closed`).not.toHaveAttribute('open')
    await group.locator('> summary').focus()
    await page.keyboard.press('Enter')
    await expect(group, `${label} opens with Enter`).toHaveAttribute('open')
    expect(await group.locator('a').first().evaluate((a) => (a as HTMLAnchorElement).href), `${label}: the parent page is first`).toBe(new URL(parent, base).href)
    await page.keyboard.press('Enter')
    await expect(group).not.toHaveAttribute('open')
  }
}

test('mobile menu', async ({ page, baseURL }) => {
  for (const theme of themes) {
    for (const { name, path } of [
      { name: 'how-it-works', path: 'how-it-works/' },
      { name: 'home', path: './' },
    ]) {
      const errors = await open(page, path, theme, 375)
      await page.getByRole('button', { name: 'Menu' }).click()
      await expectNavigationLinks(page, baseURL)
      if (name === 'home') await expectCollapsedGroups(page, baseURL)
      await page.screenshot({ path: `${outDir}site-menu-${name}-${theme}-375.png` })
      expect(errors).toEqual([])
    }
  }
})

test('home shows the site navigation on a wide screen', async ({ page, baseURL }) => {
  for (const theme of themes) {
    const errors = await open(page, './', theme, 1280)
    await expect(page.getByRole('button', { name: 'Menu' })).toBeHidden()
    await expectNavigationLinks(page, baseURL)
    await expectCollapsedGroups(page, baseURL)
    await expect(page.locator('.hero')).toBeVisible()
    await expectNoPageScroll(page)
    await page.screenshot({ path: `${outDir}site-home-nav-${theme}-1280.png` })
    expect(errors).toEqual([])
  }
})

test('search finds page text', async ({ page }) => {
  for (const theme of themes) {
    for (const width of [375, 1280]) {
      const errors = await open(page, './', theme, width)
      await page.getByRole('button', { name: 'Search' }).click()
      const dialog = page.getByRole('dialog')
      await dialog.getByRole('textbox', { name: 'Search' }).fill('pending')
      await expect(dialog.locator('.pagefind-ui__result').first()).toBeVisible()
      await expect(dialog.getByRole('link', { name: 'Issues and labels' }).first()).toBeVisible()
      await page.screenshot({ path: `${outDir}site-search-${theme}-${width}.png` })
      expect(errors).toEqual([])
    }
  }
})

test('search finds a flag on the CLI commands page', async ({ page }) => {
  const errors = await open(page, './', 'dark', 1280)
  await page.getByRole('button', { name: 'Search' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: 'Search' }).fill('delete-login')
  await expect(dialog.getByRole('link', { name: 'CLI commands' }).first()).toBeVisible()
  await page.screenshot({ path: `${outDir}site-search-cli-dark-1280.png` })
  expect(errors).toEqual([])
})

test('search finds the connector settings on the Security page', async ({ page }) => {
  const errors = await open(page, './', 'dark', 1280)
  await page.getByRole('button', { name: 'Search' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: 'Search' }).fill('deniedMcpServers')
  await expect(dialog.getByRole('link', { name: 'Security' }).first()).toBeVisible()
  expect(errors).toEqual([])
})

// Every link between the site's pages, the Privacy policy's and Support's
// included, reaches a page and an anchor that exist.
test('the pages link to pages and anchors that exist', async ({ page }) => {
  test.slow()
  const errors = await open(page, './', 'dark', 1280)
  const home = page.url()
  const links = new Set<string>()
  for (const { path } of pages) {
    await page.goto(path)
    const hrefs = await page.locator('.sl-markdown-content a[href]').evaluateAll((as) => as.map((a) => (a as HTMLAnchorElement).href))
    for (const href of hrefs) if (href.startsWith(home)) links.add(href)
  }
  expect(links.size).toBeGreaterThan(0)
  for (const href of links) {
    await page.goto(href)
    await expect(page.locator('main h1').first(), href).toBeVisible()
    await expect(page.locator('main h1').first(), href).not.toHaveText('404')
    const id = new URL(href).hash.slice(1)
    if (id) await expect(page.locator(`[id="${id}"]`), href).toHaveCount(1)
  }
  expect(errors).toEqual([])
})

// The rounded-border scan (#488) catches the accent stripe the summary cards
// once had (a wider inline-start side) and a side that differs only in colour.
test('the rounded-border scan catches a one-sided card border', async ({ page }) => {
  const cards = (found: Awaited<ReturnType<typeof unevenRoundedBorders>>) => found.filter((f) => /^article(\.|$)/.test(f.element) && f.element.includes('.card'))
  for (const path of ['cli/', 'setup/stations/']) {
    const errors = await open(page, path, 'dark', 1280)
    expect(await unevenRoundedBorders(page), `${path} before the fixture`).toEqual([])
    const stripe = await page.addStyleTag({
      content: `.sl-markdown-content :is(.card, [data-slot='summary']) { border-inline-start: 3px solid var(--nf-accent); }`,
    })
    const striped = cards(await unevenRoundedBorders(page))
    expect(striped.length, `${path}: the stripe is reported`).toBeGreaterThan(0)
    expect(striped[0].widths).toContain('3px')
    await stripe.evaluate((s) => (s as Element).remove())
    expect(await unevenRoundedBorders(page), `${path} after the stripe is removed`).toEqual([])

    await page.locator('.sl-markdown-content article.card').first().evaluate((el) => el.setAttribute('data-border-fixture', ''))
    await page.addStyleTag({ content: '.sl-markdown-content article.card[data-border-fixture] { border-inline-start-color: var(--nf-accent); }' })
    const coloured = cards(await unevenRoundedBorders(page))
    expect(coloured, `${path}: the coloured side is reported`).toHaveLength(1)
    expect(new Set(coloured[0].widths).size, `${path}: same widths`).toBe(1)
    expect(new Set(coloured[0].colors).size, `${path}: different colours`).toBe(2)
    expect(errors).toEqual([])
  }
})

// The table-word scan catches table cells that may shrink below their longest
// word again (overflow-wrap: anywhere on a cell). A two-column table stays a
// table on a phone, where this page's prose columns squeeze the other one.
test('the table-word scan catches a table that breaks words', async ({ page }) => {
  const errors = await open(page, 'setup/repository-settings/', 'dark', 375)
  expect(await brokenTableWords(page), 'before the fixture').toEqual([])
  const style = await page.addStyleTag({ content: '.sl-markdown-content :is(th, td) { overflow-wrap: anywhere; }' })
  expect((await brokenTableWords(page)).length, 'the broken words are reported').toBeGreaterThan(0)
  await style.evaluate((s) => (s as Element).remove())
  expect(await brokenTableWords(page), 'after the fixture is removed').toEqual([])
  expect(errors).toEqual([])
})

// On a child page its own group is open and the other groups stay closed.
test('the sidebar group of the current page is open', async ({ page }) => {
  for (const { label, child } of [
    { label: 'How it works', child: 'how-it-works/stages/' },
    { label: 'Run Nibfin', child: 'setup/dashboard/' },
    { label: 'Use with Claude', child: 'mcp/proposals/' },
    { label: 'In practice', child: 'live/' },
  ]) {
    const errors = await open(page, child, 'dark', 1280)
    const nav = page.getByRole('navigation', { name: 'Main' })
    for (const g of sidebarGroups) {
      const group = nav.locator('details', { has: page.locator(':scope > summary', { hasText: g.label }) }).first()
      if (g.label === label) await expect(group, `${label} is open on ${child}`).toHaveAttribute('open')
      else await expect(group, `${g.label} is closed on ${child}`).not.toHaveAttribute('open')
    }
    expect(errors).toEqual([])
  }
})

// An old section anchor of a page that was split, or of a removed section,
// opens the section's new page and anchor, which can be on the same page (the
// forwarding script of src/app/old-anchors.ts), and the new anchor exists
// once. An anchor that is still on its page stays there.
test('old anchors forward to the new page and section', async ({ page }) => {
  test.slow()
  const errors = await open(page, './', 'dark', 1280)
  const home = page.url()
  for (const [old, anchors] of Object.entries(oldAnchors)) {
    for (const [id, target] of Object.entries(anchors)) {
      const [slug, newId] = target.split('#')
      // The Home page's id and slug are empty: its URL is the base path itself.
      await page.goto(`${old ? `${old}/` : './'}#${id}`)
      await page.waitForURL(new URL(`${slug ? `${slug}/` : ''}${newId ? '#' + newId : ''}`, home).href)
      await expect(page.locator('main h1').first(), `${old}#${id}`).toBeVisible()
      if (newId) await expect(page.locator(`[id="${newId}"]`), `${old}#${id}`).toHaveCount(1)
    }
  }
  await page.goto('mcp/#what-each-client-can-do')
  await expect(page).toHaveURL(new URL('mcp/#what-each-client-can-do', home).href)
  await expect(page.locator('[id="what-each-client-can-do"]')).toHaveCount(1)
  expect(errors).toEqual([])
})
