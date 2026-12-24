import { expect, test } from '@playwright/test'

import { measureDiagram } from './diagram-fit'
import { diagramTests, expectNoPageScroll, open, outDir, sectionsOpenWithSummary, themes, widths } from './site-support'

// The How it works group of the website: its diagrams, the label rows, the
// "Read as text" disclosures (Stages and Security) and their keyboard use, and the sections of its
// Issues and labels and Security pages that came from the Setup page.

// The stage swimlane is too wide for a drawing at 80% and shows the stacked
// layout at the site's widths; the architecture fits top to bottom where the
// content column is wide enough and is stacked elsewhere. The label states show
// their own rows. Each diagram is on the child page of its section.
diagramTests('how-it-works/', [{ name: 'home-flow', caption: 'The six steps of one Issue', items: 6, first: 'Issue: You, or the Scope stage for a request', shown: ['LR', 'TB', 'stacked'] }])
diagramTests('how-it-works/verification/', [{ name: 'verification-line', caption: 'The verification line', items: 8, first: 'Merge', shown: ['LR', 'TB', 'stacked'] }])
diagramTests('how-it-works/stages/', [{ name: 'stages', caption: 'The stages, by role', items: 8, first: 'Split into Issues', shown: ['stacked'] }])
diagramTests('how-it-works/issues-and-labels/', [
  { name: 'labels', caption: 'Label states, checked in order', items: 32, first: 'The Issue is closed. Lane: Checks, in order. Leads to closed (yes)', shown: ['rows'] },
])
diagramTests('how-it-works/security/', [{ name: 'architecture', caption: 'Where Nibfin runs', items: 10, first: 'gh nibfin: setup, station add, init', shown: ['TB', 'stacked'] }])

// The label states read one check per row (#476): at 1280 px the rows are at
// most about half the 2,533 px the top-to-bottom drawing took, and shorter at
// 1920 px, in both themes.
for (const theme of themes) {
  test(`label states rows are compact ${theme}`, async ({ page }) => {
    const heights: number[] = []
    for (const [width, most] of [
      [1280, 1270],
      [1920, 1270],
    ] as const) {
      const errors = await open(page, 'how-it-works/issues-and-labels/', theme, width)
      const figure = page.locator('figure[data-slot=diagram]', { has: page.getByText('Label states, checked in order', { exact: true }) })
      const fit = await measureDiagram(figure)
      expect(fit.shown).toEqual(['rows'])
      expect(fit.height, `label states ${width}px ${theme} height`).toBeLessThanOrEqual(most)
      heights.push(fit.height!)
      expect(errors).toEqual([])
    }
    expect(heights[1]).toBeLessThanOrEqual(heights[0])
  })
}

// The architecture figure sits under its heading.
test('how-it-works architecture diagram sits under its heading', async ({ page }) => {
  const errors = await open(page, 'how-it-works/security/', 'dark', 1280)
  await expect(page.getByRole('heading', { name: 'Architecture', exact: true })).toBeVisible()
  const figure = page.locator('main [data-slot=diagram]').filter({ hasText: 'Where Nibfin runs' })
  await expect(figure).toHaveCount(1)
  const below = await figure.evaluate((f) => {
    const h = document.getElementById('architecture')
    return h !== null && Boolean(h.compareDocumentPosition(f) & Node.DOCUMENT_POSITION_FOLLOWING)
  })
  expect(below).toBe(true)
  expect(errors).toEqual([])
})

// How it works folds the prose that repeats its Stages and Security diagrams
// into closed "Read as text" disclosures; the headings stay outside them, so
// every section anchor still exists.
const textDisclosurePages = [
  { key: 'stages', path: 'how-it-works/stages/', anchors: ['the-stages', 'token-usage', 'saving-tokens', 'traditional-mode'], hidden: 'Approved requirements are split into ordered Issues', list: 'ol > li', items: 5 },
  { key: 'architecture', path: 'how-it-works/security/', anchors: ['architecture', 'security', 'who-can-start-work', 'github-permissions', 'your-proposal-is-private', 'the-claude-login-and-connectors', 'what-a-job-loads', 'pointing-the-agent-at-your-specification', 'limiting-connectors', 'what-keeps-or-removes-these-settings', 'openssf-scorecard'], hidden: undefined, list: 'ul > li', items: 7 },
]

for (const theme of themes) {
  for (const p of textDisclosurePages) {
    test(`how-it-works ${p.key} text disclosure ${theme}`, async ({ page }) => {
      for (const width of widths) {
        const errors = await open(page, p.path, theme, width)
        const disclosures = page.locator('.sl-markdown-content details', { has: page.locator('> summary', { hasText: 'Read as text' }) })
        await expect(disclosures).toHaveCount(1)
        await expect(disclosures.locator('> summary')).toHaveText('Read as text')
        await expect(disclosures).not.toHaveAttribute('open')
        await expect(disclosures.locator('h2, h3')).toHaveCount(0)
        for (const id of p.anchors) await expect(page.locator(`.sl-markdown-content [id="${id}"]`)).toHaveCount(1)
        if (p.hidden) await expect(page.getByText(p.hidden)).toBeHidden()
        await expectNoPageScroll(page)
        await page.screenshot({ path: `${outDir}site-how-it-works-${p.key}-closed-${theme}-${width}.png`, fullPage: true })
        await disclosures.locator('> summary').click()
        await expect(disclosures).toHaveAttribute('open')
        if (p.items) await expect(disclosures.locator(p.list)).toHaveCount(p.items)
        if (p.hidden) await expect(page.getByText(p.hidden)).toBeVisible()
        await expectNoPageScroll(page)
        await page.screenshot({ path: `${outDir}site-how-it-works-${p.key}-open-${theme}-${width}.png`, fullPage: true })
        expect(errors).toEqual([])
      }
    })
  }
}

// Issues and labels has no "Read as text" block: the chart carries its own
// caption, and the section anchors stay on the page.
test('issues and labels has no text disclosure and keeps its anchors', async ({ page }) => {
  for (const theme of themes) {
    const errors = await open(page, 'how-it-works/issues-and-labels/', theme, 1280)
    await expect(page.locator('.sl-markdown-content details', { has: page.locator('> summary', { hasText: 'Read as text' }) })).toHaveCount(0)
    for (const id of ['labels-and-states', 'pending-and-pause', 'automatic-and-manual-issues', 'working-with-several-people', 'who-gets-the-job', 'consent-before-work-starts']) {
      await expect(page.locator(`.sl-markdown-content [id="${id}"]`)).toHaveCount(1)
    }
    await expectNoPageScroll(page)
    expect(errors).toEqual([])
  }
})

test('keyboard opens a How it works text disclosure', async ({ page }) => {
  for (const theme of themes) {
    const errors = await open(page, 'how-it-works/stages/', theme, 1280)
    const summary = page.locator('.sl-markdown-content details > summary').first()
    await summary.focus()
    await page.keyboard.press('Enter')
    await expect(page.locator('.sl-markdown-content details').first()).toHaveAttribute('open')
    await expect(summary).toBeFocused()
    const box = (await summary.boundingBox())!
    await page.screenshot({
      path: `${outDir}site-how-it-works-summary-focus-${theme}-1280.png`,
      clip: { x: box.x - 16, y: box.y - 16, width: box.width + 32, height: box.height + 120 },
    })
    expect(errors).toEqual([])
  }
})

// The section that moved here from the Setup page opens with a summary card.
test('the Issues and labels section about people opens with a summary', async ({ page }) => {
  const errors = await open(page, 'how-it-works/issues-and-labels/', 'dark', 1280)
  const id = 'working-with-several-people'
  const found = (await sectionsOpenWithSummary(page)).filter((s) => s.id === id)
  expect(found, id).toEqual([{ id, summary: true }])
  expect(errors).toEqual([])
})

// Verification and Security lead with their figure: no table, list or block
// comes before it, and Verification keeps its section anchors.
for (const [path, name] of [
  ['how-it-works/verification/', 'verification-line'],
  ['how-it-works/security/', 'architecture'],
]) {
  test(`${name} is the first graphic of its page`, async ({ page }) => {
    const errors = await open(page, path, 'dark', 1280)
    const first = await page.locator('.sl-markdown-content').evaluate((c) => c.querySelector('figure, table, ul, ol, details, .card')?.getAttribute('data-diagram'))
    expect(first).toBe(name)
    expect(errors).toEqual([])
  })
}

test('every Verification anchor exists once and is outside a disclosure', async ({ page }) => {
  const errors = await open(page, 'how-it-works/verification/', 'dark', 1280)
  for (const id of ['why-verify-after-the-merge', 'how-the-line-runs', 'who-gets-the-fix']) {
    const target = page.locator(`main [id="${id}"]`)
    await expect(target, id).toHaveCount(1)
    await expect(target, id).toBeVisible()
  }
  expect(errors).toEqual([])
})

// The Claude login section folds its examples in closed <details> that the
// keyboard opens.
test('the Claude login section folds advanced detail', async ({ page }) => {
  const errors = await open(page, 'how-it-works/security/', 'dark', 1280)
  const folded = page.locator('.sl-markdown-content details')
  await expect(folded.locator('> summary')).toHaveText(['Read as text', 'What each credential can reach', 'What each person or App can start', 'Outsiders, spam and Discussions', 'Nibfin App: permissions and events', 'Nibfin Plus: permissions and events', 'Example rule in .rulesync/rules/', 'Example settings.json', 'Naming rules and caveats', 'A harmless warning in the Job log', 'How image updates, upgrade and station remove treat these settings', 'Why each of the three checks stays low', 'What a change passes instead of a second person’s approval'])
  for (const d of await folded.all()) await expect(d).not.toHaveAttribute('open')
  await expect(page.getByText('"deniedMcpServers": [')).toBeHidden()
  await folded.nth(7).locator('> summary').focus()
  await page.keyboard.press('Enter')
  await expect(folded.nth(7)).toHaveAttribute('open')
  await expect(page.getByText('"deniedMcpServers": [')).toBeVisible()
  expect(errors).toEqual([])
})

// The parent page is led by the Issue flow figure and links to all four children.
test('the How it works parent page leads with the flow and links to its children', async ({ page }) => {
  const errors = await open(page, 'how-it-works/', 'dark', 1280)
  const content = page.locator('.sl-markdown-content')
  const firstFigure = await content.evaluate((c) => c.querySelector('figure')?.getAttribute('data-diagram'))
  expect(firstFigure).toBe('home-flow')
  for (const [title, href] of [
    ['Issues and labels', 'issues-and-labels/'],
    ['The stages', 'stages/'],
    ['Verification', 'verification/'],
    ['Security', 'security/'],
  ]) {
    await expect(content.getByRole('link', { name: title }).first()).toHaveAttribute('href', href)
  }
  await expect(content.locator('#what-nibfin-owns-and-what-your-project-owns')).toHaveCount(1)
  expect(errors).toEqual([])
})

// How it works has one Key terms block, closed by default, that names the eight
// terms Home and Get started link their first use to.
test('How it works has one collapsible Key terms block with the core terms', async ({ page }) => {
  const errors = await open(page, 'how-it-works/', 'dark', 1280)
  const content = page.locator('.sl-markdown-content')
  await expect(content.locator('#key-terms')).toHaveCount(1)
  const block = content.locator('details').first()
  await expect(block).not.toHaveAttribute('open')
  const text = (await block.textContent()) ?? ''
  for (const term of ['Proposal', 'station', 'Worker', 'Scope', 'Shape', 'Deliver', 'Review', 'request', 'scope']) expect(text).toContain(term)
  expect(errors).toEqual([])
})

// The Proposal privacy section sits outside every disclosure and links to the Privacy policy.
test('security shows the Proposal privacy section without a click', async ({ page }) => {
  const errors = await open(page, 'how-it-works/security/', 'dark', 390)
  const heading = page.locator('.sl-markdown-content h2#your-proposal-is-private')
  await expect(heading).toBeVisible()
  const items = page.locator('.sl-markdown-content ul li', { hasText: 'explicit access' })
  await expect(items).toBeVisible()
  await expect(page.getByText('does not read it, share it or use it to train any model')).toBeVisible()
  await expect(page.locator('.sl-markdown-content a[href$="/privacy/#proposals"]')).toHaveCount(1)
  expect(errors).toEqual([])
})
