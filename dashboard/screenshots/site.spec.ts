import { expect, test, type Page } from '@playwright/test'

import { unevenRoundedBorders } from './border-scan'
import { expectDiagramFits } from './diagram-fit'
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
test('search finds text inside a closed How it works disclosure', async ({ page }) => {
  const errors = await open(page, './', 'dark', 1280)
  await page.getByRole('button', { name: 'Search' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: 'Search' }).fill('boundaries')
  await expect(dialog.getByRole('link', { name: 'How it works' }).first()).toBeVisible()
  expect(errors).toEqual([])
})

test('keyboard reaches the skip link first', async ({ page }) => {
  const errors = await open(page, './', 'dark', 1280)
  await page.keyboard.press('Tab')
  await expect(page.locator(':focus')).toHaveText('Skip to content')
  expect(errors).toEqual([])
})

// Every page is a link in the navigation: each page's address is among the
// visible links of the Main navigation.
async function expectNavigationLinks(page: Page, base: string | undefined) {
  const nav = page.getByRole('navigation', { name: 'Main' })
  const hrefs = await nav.locator('a[href]').evaluateAll((as) => as.filter((a) => a.checkVisibility()).map((a) => (a as HTMLAnchorElement).href))
  for (const { name, path } of pages) expect(hrefs, `${name}: a visible link in the navigation`).toContain(new URL(path, base).href)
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
      await expect(dialog.getByRole('link', { name: 'How it works' }).first()).toBeVisible()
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

test('search finds the connector settings on the Setup page', async ({ page }) => {
  const errors = await open(page, './', 'dark', 1280)
  await page.getByRole('button', { name: 'Search' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: 'Search' }).fill('deniedMcpServers')
  await expect(dialog.getByRole('link', { name: 'Setup and management' }).first()).toBeVisible()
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
  for (const path of ['cli/', 'setup/']) {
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
