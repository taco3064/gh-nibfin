import { expect, test, type Page } from '@playwright/test'

import { marketplaceUrl, connectorDirectoryUrl } from '../src/app/lib/store-links'
import { event, liveData, longRepo, longTitle, runnerNames, trendCounts, withoutDays, withoutIssues, withoutJobs, withoutPracticeCounts } from './live-site-fixtures'
import { expectNoPageScroll, mockWorker, open, outDir, themes, widths } from './site-support'

// The Overview group of the website: Home, Measured results and Live. The
// Live page's Worker stream is mocked, so no test reaches the network. Console
// errors fail each test.

const repoView = (page: Page) => page.locator('[data-view=repo]')

// On a phone the graph starts in a closed block; open it by its title.
async function openGraph(page: Page, width: number) {
  if (width >= 768) return
  await page.locator('[data-slot=graph-fold] > summary').click()
  await expect(repoView(page).locator('[data-slot=dependency-graph]')).toBeVisible()
}

async function expectNoOperation(page: Page) {
  const view = repoView(page)
  for (const a of ['pause', 'resume', 'init', 'upgrade', 'open-repo']) await expect(view.locator(`[data-action=${a}]`)).toHaveCount(0)
  await expect(view.locator('[data-slot=manual-entry]')).toHaveCount(0)
  await expect(view.getByRole('checkbox')).toHaveCount(0)
}

async function expectNoRunnerName(page: Page) {
  const text = await page.locator('body').innerText()
  for (const name of runnerNames) expect(text).not.toContain(name)
}

for (const theme of themes) {
  test(`live page states ${theme}`, async ({ page }) => {
    for (const width of widths) {
      const errors = await open(page, 'live/', theme, width)
      await expect(page.locator('[data-slot=live-connection]')).toHaveText('Live')
      await expect(page.locator('[data-slot=freshness]')).toContainText('Current')
      await expect(page.locator('[data-slot=summary-created] [data-slot=rolling-number]')).toHaveAttribute('data-value', '128')
      await expect(page.locator('[data-slot=runner-card]')).toHaveCount(4)
      await expect(page.locator('[data-slot=capacity-counts]')).toHaveText('4 jobs · 3 busy · 1 idle')
      await expect(page.locator('[data-slot=offline-hosts]')).toContainText('1 station is offline')
      await expect(page.locator('[data-slot=queue]')).toHaveText('5 queued · 3 running')
      await expect(page.locator('[data-note=runners-error]')).toHaveCount(0)
      const jobs = page.locator('[data-slot=runner-job]')
      await expect(jobs).toHaveCount(3)
      await expect(jobs.first().locator('[data-slot=job-issue]')).toHaveText(`${longRepo}#12345`)
      await expect(jobs.first().locator('[data-slot=job-title]')).toHaveText(longTitle)
      await expect(jobs.first().locator('[data-slot=job-stage]')).toHaveText('Stage: deliver')
      await expect(jobs.first().locator('[data-slot=job-provider]')).toHaveText('(claude)')
      // The job without a title shows the rest, with no title line.
      await expect(jobs.nth(1).locator('[data-slot=job-issue]')).toHaveText('taco3064/gh-nibfin#7')
      await expect(jobs.nth(1).locator('[data-slot=job-title]')).toHaveCount(0)
      // Long values wrap inside their card instead of being clipped.
      expect(await jobs.evaluateAll((els) => els.flatMap((el) => [el, ...el.querySelectorAll('*')]).filter((el) => el.clientWidth > 0 && el.scrollWidth > el.clientWidth + 1).length)).toBe(0)
      await page.locator('[data-slot=capacity]').screenshot({ path: `${outDir}site-live-jobs-${theme}-${width}.png` })
      await expect(repoView(page).locator('[data-slot=repo-link]')).toHaveAttribute('href', 'https://github.com/taco3064/nibfin-core')
      await openGraph(page, width)
      await expect(repoView(page).locator('[data-slot=dependency-graph]')).toContainText('Showing 54 of 54 open Issues')
      // The same node graph, read-only: closed blockers are markers and the
      // layout follows the width.
      const graph = repoView(page).getByRole('region', { name: 'Dependency graph', exact: true })
      await expect(graph).toHaveAttribute('data-direction', width < 700 ? 'TB' : 'LR')
      await expect(graph.locator('[data-slot=closed-blockers]').first()).toBeVisible()
      expect(await graph.locator('[data-slot=edges] path[data-edge]').count()).toBeGreaterThan(0)
      await expectNoOperation(page)
      await expectNoRunnerName(page)
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-live-full-${theme}-${width}.png`, fullPage: true })
      expect(errors).toEqual([])
    }
  })
}

for (const theme of themes) {
  test(`live page delivered trend and capacity ${theme}`, async ({ page }) => {
    const worker = await mockWorker(page)
    worker.greeting = [event({ event: 'checked', at: new Date().toISOString() }), event({ event: 'snapshot', at: '2026-11-25T08:00:00Z', result: liveData(128, 57, true) })]
    for (const width of widths) {
      const errors = await open(page, 'live/', theme, width, worker)
      const trend = page.locator('[data-slot=summary] [data-slot=delivered-trend]')
      await expect(trend).toBeVisible()
      // The trend has its own row below both stat cards, not inside either.
      await expect(page.locator('[data-slot=summary-delivered] [data-slot=delivered-trend], [data-slot=summary-created] [data-slot=delivered-trend]')).toHaveCount(0)
      const row = await trend.locator('xpath=..').boundingBox()
      const cards = await page.locator('[data-slot=summary] dl').boundingBox()
      expect(row && cards && row.y >= cards.y + cards.height).toBe(true)
      // From 768 px the row spans both columns.
      if (width >= 768) expect(Math.abs((row?.width ?? 0) - (cards?.width ?? 0))).toBeLessThanOrEqual(1)
      await expect(trend.locator('figcaption')).toHaveText(`Delivered per day, last 7 days (${trendCounts.reduce((a, b) => a + b, 0)} in total)`)
      const days = trend.locator('[data-slot=trend-day]')
      await expect(days).toHaveCount(7)
      expect(await days.evaluateAll((lis) => lis.map((li) => Number(li.getAttribute('data-value'))))).toEqual(trendCounts)
      // Each day's date and exact count are text, today last.
      await expect(days.first()).toContainText('Sat 21 Nov: 4 delivered')
      await expect(days.last()).toContainText('Fri 27 Nov: 3 delivered (today)')
      // The day without a delivery has only the baseline.
      await expect(days.nth(2).locator('[data-slot=trend-bar]')).toHaveCount(0)
      await expect(days.nth(4).locator('[data-slot=trend-bar]')).toHaveAttribute('style', 'height: 100%;')

      await expect(page.locator('[data-slot=runner-card][data-runner-state=busy]')).toHaveCount(4)
      await expectNoPageScroll(page)
      await expectNoRunnerName(page)
      await page.locator('[data-slot=summary]').screenshot({ path: `${outDir}site-live-trend-${theme}-${width}.png` })
      await page.locator('[data-slot=capacity]').screenshot({ path: `${outDir}site-live-capacity-${theme}-${width}.png` })
      expect(errors).toEqual([])
    }
  })
}

// The default repository has one unread blocker list, and gh-nibfin's Issues
// cannot be read at all: a phone shows both without opening the block.
test('live page marks failed reads on a phone with the graph closed', async ({ page }) => {
  for (const theme of themes) {
    const errors = await open(page, 'live/', theme, 375)
    const view = repoView(page)
    await expect(view.locator('[data-note=graph-partial]')).toBeVisible()
    await expect(view.locator('[data-slot=graph-fold]')).not.toHaveAttribute('open')
    await view.screenshot({ path: `${outDir}site-live-partial-${theme}-375.png` })
    await view.locator('[data-action=change-repo]').click()
    await view.locator('[data-repo-entry="taco3064/gh-nibfin"]').click()
    await expect(view.locator('[data-note=issues-error]')).toBeVisible()
    await expect(view.locator('[data-slot=graph-fold]')).toHaveCount(0)
    await expectNoPageScroll(page)
    await view.screenshot({ path: `${outDir}site-live-issues-error-${theme}-375.png` })
    expect(errors).toEqual([])
  }
})

test('live page without job details keeps the busy text', async ({ page }) => {
  const worker = await mockWorker(page)
  worker.greeting = [event({ event: 'checked', at: new Date().toISOString() }), event({ event: 'snapshot', at: '2026-11-25T08:00:00Z', result: withoutJobs(liveData()) })]
  for (const theme of themes) {
    for (const width of widths) {
      const errors = await open(page, 'live/', theme, width, worker)
      const busy = page.locator('[data-slot=runner-card][data-runner-state=busy]')
      await expect(busy).toHaveCount(3)
      await expect(busy.first().locator('[data-slot=runner-text]')).toHaveText('Working on an Issue.')
      await expect(page.locator('[data-slot=runner-job]')).toHaveCount(0)
      await expect(page.locator('[data-note=runners-error]')).toHaveCount(0)
      await expectNoRunnerName(page)
      await expectNoPageScroll(page)
      await page.locator('[data-slot=capacity]').screenshot({ path: `${outDir}site-live-no-jobs-${theme}-${width}.png` })
      expect(errors).toEqual([])
    }
  }
})

test('live page tells an online station with no free place from none online', async ({ page }) => {
  const worker = await mockWorker(page)
  const data = liveData()
  const result = { ...data, runners: { ...data.runners, online: 1, shared: { total: 0, busy: 0 } } }
  worker.greeting = [event({ event: 'checked', at: new Date().toISOString() }), event({ event: 'snapshot', at: '2026-11-25T08:00:00Z', result })]
  for (const theme of themes) {
    const errors = await open(page, 'live/', theme, 390, worker)
    const capacity = page.locator('[data-slot=capacity]')
    await expect(capacity.locator('[data-empty=runners]')).toHaveText('A station is online, but it has no free place for these repositories right now, for example because it is busy with other work.')
    await expect(capacity).toContainText('The number of jobs can change, because the station also works on other repositories.')
    await expect(capacity.locator('[data-slot=runner-card]')).toHaveCount(0)
    await expectNoPageScroll(page)
    await capacity.screenshot({ path: `${outDir}site-live-no-place-${theme}-390.png` })
    expect(errors).toEqual([])
  }
})

test('live page without a trend shows no chart', async ({ page }) => {
  const worker = await mockWorker(page)
  const data = withoutDays(liveData())
  worker.greeting = [event({ event: 'checked', at: new Date().toISOString() }), event({ event: 'snapshot', at: '2026-11-25T08:00:00Z', result: data })]
  for (const theme of themes) {
    for (const width of widths) {
      const errors = await open(page, 'live/', theme, width, worker)
      await expect(page.locator('[data-slot=summary-delivered] [data-slot=rolling-number]')).toHaveAttribute('data-value', '57')
      await expect(page.locator('[data-slot=delivered-trend]')).toHaveCount(0)
      await expectNoPageScroll(page)
      await page.locator('[data-slot=summary]').screenshot({ path: `${outDir}site-live-no-trend-${theme}-${width}.png` })
      expect(errors).toEqual([])
    }
  }
})

test('live page Issue lists have no list markers', async ({ page }) => {
  for (const theme of themes) {
    for (const width of [375, 1280]) {
      const errors = await open(page, 'live/', theme, width)
      await openGraph(page, width)
      // The short list of Issues without dependencies shows its groups open
      // with full Issue items (#496).
      await expect(repoView(page).locator('[data-slot=unlinked] article[data-issue]')).toHaveCount(7)
      await expect(repoView(page).locator('[data-slot=unlinked] [data-unlinked-row]')).toHaveCount(0)
      for (const b of await repoView(page).locator('[data-slot=unlinked] [data-unlinked-group] > [data-slot=collapsible-trigger]').all()) {
        await expect(b).toHaveAttribute('aria-expanded', 'true')
      }
      for (const selector of ['[data-slot=unlinked] [data-unlinked-group] ul', '[data-slot=unread] > ul']) {
        const lists = repoView(page).locator(selector)
        expect(await lists.count()).toBeGreaterThan(0)
        for (const list of await lists.all()) {
          await expect(list).toBeVisible()
          expect(await list.evaluate((ul) => getComputedStyle(ul).paddingLeft)).toBe('0px')
          const markers = await list.locator('li').evaluateAll((lis) => lis.map((li) => getComputedStyle(li).listStyleType))
          expect(markers.length).toBeGreaterThan(0)
          for (const m of markers) expect(m).toBe('none')
        }
      }
      await page.locator('[data-slot=unlinked]').scrollIntoViewIfNeeded()
      await page.screenshot({ path: `${outDir}site-live-lists-${theme}-${width}.png` })
      expect(errors).toEqual([])
    }
  }
  // The site's Markdown lists keep their bullets.
  await open(page, 'cli/', 'dark', 1280)
  expect(await page.locator('.sl-markdown-content > ul > li').first().evaluate((li) => getComputedStyle(li).listStyleType)).not.toBe('none')
})

test('live page: runs dialog, links and the repository picker', async ({ page }) => {
  for (const theme of themes) {
    for (const width of [375, 1280]) {
      const errors = await open(page, 'live/', theme, width)
      await openGraph(page, width)
      const view = repoView(page)
      const item = view.locator('[data-issue="https://github.com/taco3064/nibfin-core/issues/67"]').first()
      const bar = view.locator('[data-issue="https://github.com/taco3064/nibfin-core/issues/66"] [data-slot=run-strip]').getByRole('img')
      await expect(bar).toHaveCount(1)
      await expect(bar).toHaveAccessibleName(/^Nibfin · taco3064\/nibfin-core#66 · shape, success, /)
      await expect(item.locator('[data-slot=run-strip]')).toContainText('No runs')
      await expect(view.locator('[data-slot=run-legend]')).toBeVisible()
      await item.getByRole('button', { name: /^Run history of #67/ }).click()
      const dialog = page.getByRole('dialog')
      await expect(dialog.locator('[data-note=truncated]')).toContainText('only the newest runs were read')
      await page.screenshot({ path: `${outDir}site-live-runs-${theme}-${width}.png` })
      await page.keyboard.press('Escape')
      await expect(dialog).toBeHidden()
      for (const href of await view.locator('a[href]').evaluateAll((as) => as.map((a) => a.getAttribute('href') ?? ''))) {
        expect(href).toMatch(/^https:\/\/github\.com\//)
      }

      await view.locator('[data-action=change-repo]').click()
      await expect(view.locator('[data-repo-entry]')).toHaveCount(4)
      await expect(view.locator('[data-slot=picker]')).not.toContainText('no permission reported')
      await page.screenshot({ path: `${outDir}site-live-picker-${theme}-${width}.png` })
      await view.locator('[data-repo-entry="taco3064/gh-nibfin"]').click()
      await expect(view.locator('[data-note=issues-error]')).toContainText('HTTP 502')
      await view.locator('[data-action=change-repo]').click()
      await view.locator('[data-repo-entry="taco3064/nibfin-e2e"]').click()
      await expect(view.locator('[data-empty=issues]')).toBeVisible()
      await expectNoOperation(page)
      await expectNoPageScroll(page)
      expect(errors).toEqual([])
    }
  }
})

test('live page updates without a reload, shows errors and reconnects', async ({ page }) => {
  const worker = await mockWorker(page)
  const errors = await open(page, 'live/', 'dark', 1280, worker)
  await expect(page.locator('[data-slot=live-connection]')).toHaveText('Live')
  await repoView(page).locator('[data-action=change-repo]').click()
  await repoView(page).locator('[data-repo-entry="taco3064/nibfin-e2e"]').click()
  expect(await page.evaluate(() => document.getAnimations().length)).toBeGreaterThan(0)

  worker.send(event({ event: 'snapshot', at: '2026-11-25T08:05:00Z', result: liveData(131, 1059, true) }))
  await expect(page.locator('[data-slot=summary-created] [data-slot=rolling-number]')).toHaveAttribute('data-value', '131')
  await expect(page.locator('[data-slot=summary-delivered] [data-slot=rolling-number]')).toHaveAttribute('data-value', '1059')
  await expect(page.locator('[data-slot=capacity-counts]')).toHaveText('4 jobs · 4 busy · 0 idle')
  // The chosen repository stays through a new snapshot.
  await expect(repoView(page).locator('[data-slot=repo-link]')).toHaveAttribute('href', 'https://github.com/taco3064/nibfin-e2e')
  await page.waitForTimeout(800)
  await page.screenshot({ path: `${outDir}site-live-updated-dark-1280.png` })

  worker.send(event({ event: 'error', source: 'github', error: { code: 'github_api_failed', message: 'GET search/issues: HTTP 502' } }))
  await expect(page.locator('[data-note=check-error]')).toContainText('GitHub check failed: github_api_failed: GET search/issues: HTTP 502')

  worker.greeting = [event({ event: 'snapshot', at: '2026-11-25T08:05:00Z', result: liveData(131, 1059, true) })]
  worker.close()
  await expect(page.locator('[data-slot=live-connection]')).toHaveText('Disconnected: reconnecting')
  await expect(page.locator('[data-note=kept]')).toBeVisible()
  await expect(page.locator('[data-slot=runner-card]')).toHaveCount(4)
  await page.screenshot({ path: `${outDir}site-live-disconnected-dark-1280.png` })
  await expect(page.locator('[data-slot=live-connection]')).toHaveText('Live', { timeout: 10_000 })
  await expect(page.locator('[data-note=kept]')).toHaveCount(0)
  await expectNoRunnerName(page)
  expect(errors).toEqual([])
})

// A snapshot without Issues that stand in the graph used to blank the whole
// page (#454): the graph redraws, and the rest of the page stays.
for (const width of [375, 1280]) {
  test(`live page redraws the graph when Issues leave it and come back ${width}`, async ({ page }) => {
    const worker = await mockWorker(page)
    const errors = await open(page, 'live/', 'dark', width, worker)
    const view = repoView(page)
    const graph = view.getByRole('region', { name: 'Dependency graph', exact: true })
    const node = (n: number) => graph.locator(`[data-issue="https://github.com/taco3064/nibfin-core/issues/${n}"]`)
    await openGraph(page, width)
    await expect(view.locator('[data-slot=dependency-graph]')).toContainText('Showing 54 of 54 open Issues')
    await expect(node(15)).toHaveCount(1)
    const edges = await graph.locator('[data-slot=edges] path[data-edge]').count()

    worker.send(event({ event: 'snapshot', at: '2026-11-25T08:05:00Z', result: withoutIssues(liveData(131, 58), [15, 16, 25]) }))
    await expect(view.locator('[data-slot=dependency-graph]')).toContainText('Showing 51 of 51 open Issues')
    await expect(graph).toBeVisible()
    for (const n of [15, 16, 25]) await expect(node(n)).toHaveCount(0)
    await expect(node(17)).toHaveCount(1)
    await expect.poll(() => graph.locator('[data-slot=edges] path[data-edge]').count()).toBeLessThan(edges)
    await expect(page.locator('[data-slot=summary-created] [data-slot=rolling-number]')).toHaveAttribute('data-value', '131')
    await expect(page.locator('[data-slot=runner-card]')).toHaveCount(4)
    await expect(view.locator('[data-action=change-repo]')).toBeVisible()
    await expect(page.locator('[data-note=graph-error]')).toHaveCount(0)
    await page.screenshot({ path: `${outDir}site-live-removed-dark-${width}.png`, fullPage: true })

    // They come back, linked as before.
    worker.send(event({ event: 'snapshot', at: '2026-11-25T08:10:00Z', result: liveData(131, 58) }))
    await expect(view.locator('[data-slot=dependency-graph]')).toContainText('Showing 54 of 54 open Issues')
    for (const n of [15, 16, 25]) await expect(node(n)).toHaveCount(1)
    await expect.poll(() => graph.locator('[data-slot=edges] path[data-edge]').count()).toBe(edges)
    await expect(page.locator('[data-note=graph-error]')).toHaveCount(0)
    expect(errors).toEqual([])
  })
}

// How it works draws the Issue flow (#457): the pipeline diagram with its
// legend and reading list; which drawing shows, its fit and its screenshot are
// the site-wide diagram checks'.
test('the Issue flow shows as a pipeline', async ({ page }) => {
  for (const theme of themes) {
    for (const width of widths) {
      const errors = await open(page, 'how-it-works/', theme, width)
      const figure = page.locator('figure[data-slot=diagram]')
      await expect(figure).toHaveCount(1)
      await expect(figure.locator('[data-slot=diagram-legend]')).toBeVisible()
      await expect(figure.locator('[data-slot=diagram-legend] li')).toHaveCount(4)
      await expect(figure.locator('ol.sr-only > li')).toHaveCount(6)
      await expect(figure.locator('ol.sr-only > li').last()).toContainText('Who acts: Nibfin, no agent.')
      await expectNoPageScroll(page)
      expect(errors).toEqual([])
    }
  }
})

test('home badges link both public listings under the hero', async ({ page }) => {
  for (const theme of themes) {
    for (const width of widths) {
      const errors = await open(page, './', theme, width)
      await expect(page.locator('.hero .actions a')).toHaveCount(2)
      const badges = page.locator('[data-slot=store-badges] a')
      await expect(badges).toHaveText(['Claude', 'GitHub'])
      for (const [i, [name, href]] of [['Claude connector directory', connectorDirectoryUrl], ['GitHub Marketplace', marketplaceUrl]].entries()) {
        await expect(badges.nth(i)).toHaveAttribute('href', href!)
        await expect(badges.nth(i)).toHaveAttribute('title', name!)
        await expect(badges.nth(i)).toHaveAccessibleName(name!)
      }
      await expectNoPageScroll(page)
      await page.locator('.hero').screenshot({ path: `${outDir}site-home-hero-${theme}-${width}.png` })
      expect(errors).toEqual([])
    }
  }
})

test('the Issue flow respects reduced motion', async ({ page }) => {
  const flowing = () =>
    page.evaluate(() =>
      document
        .getAnimations()
        .filter((a) => a instanceof CSSAnimation && a.animationName === 'nf-diagram-flow')
        .filter((a) => (a.effect as KeyframeEffect | null)?.target?.closest('figure[data-slot=diagram]')).length,
    )
  // A straight overlay has an empty box, so read its display instead. Only the
  // drawing that shows at this width is read.
  const overlayDisplay = () =>
    page
      .locator('figure[data-slot=diagram] svg:visible [data-slot=diagram-flow]')
      .evaluateAll((ps) => [...new Set(ps.map((p) => getComputedStyle(p).display))])
  let errors = await open(page, 'how-it-works/', 'dark', 1280)
  // Without reduced motion a dash flows along every shown edge.
  expect(await flowing()).toBeGreaterThan(0)
  expect(await overlayDisplay()).toEqual(['inline'])
  expect(errors).toEqual([])

  await page.emulateMedia({ reducedMotion: 'reduce' })
  errors = await open(page, 'how-it-works/', 'dark', 1280)
  expect(await flowing()).toBe(0)
  // Nothing in the figure moves, and the overlay is not shown.
  const moving = await page.evaluate(
    () => document.getAnimations().filter((a) => (a.effect as KeyframeEffect | null)?.target?.closest('figure[data-slot=diagram]')).length,
  )
  expect(moving).toBe(0)
  expect(await overlayDisplay()).toEqual(['none'])
  await page.locator('figure[data-slot=diagram]').screenshot({ path: `${outDir}site-flow-reduced-dark-1280.png` })
  expect(errors).toEqual([])
})

test('live page respects reduced motion', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const worker = await mockWorker(page)
  const errors = await open(page, 'live/', 'light', 1280, worker)
  await expect(page.locator('[data-slot=runner-card][data-runner-state=busy]')).toHaveCount(3)
  worker.send(event({ event: 'snapshot', at: '2026-11-25T08:05:00Z', result: liveData(131, 58, true) }))
  await expect(page.locator('[data-slot=summary-created] [data-slot=rolling-number]')).toHaveAttribute('data-value', '131')
  // The trend bars are there.
  await expect(page.locator('[data-slot=trend-bar]')).toHaveCount(6)
  await page.locator('[data-slot=summary]').screenshot({ path: `${outDir}site-live-trend-reduced-light-1280.png` })
  // Nothing moves: no keyframe animation and no transform transition. The
  // shared badges keep their short color transitions.
  const moving = await page.evaluate(() =>
    document
      .getAnimations()
      .filter((a) => !(a instanceof CSSTransition) || !['color', 'background-color', 'border-color', 'box-shadow'].includes(a.transitionProperty))
      .map((a) => (a instanceof CSSAnimation ? a.animationName : (a as CSSTransition).transitionProperty)),
  )
  expect(moving).toEqual([])
  expect(errors).toEqual([])
})

test('live page without data, stale and before a check', async ({ page }) => {
  const worker = await mockWorker(page)
  worker.greeting = []
  let errors = await open(page, 'live/', 'dark', 375, worker)
  await expect(page.locator('[data-slot=live-connection]')).toHaveText('Connecting…')
  await expect(page.locator('[data-slot=summary-created]')).toContainText('Not read yet')
  await expect(repoView(page)).toContainText('Reading repositories…')
  await page.screenshot({ path: `${outDir}site-live-empty-dark-375.png`, fullPage: true })
  worker.send(event({ event: 'error', source: 'github', error: { code: 'auth_unavailable', message: 'the Worker has no GITHUB_TOKEN secret' } }))
  await expect(page.locator('[data-note=check-error]')).toContainText('auth_unavailable')
  expect(errors).toEqual([])

  const stale = await mockWorker(page)
  stale.greeting = [event({ event: 'checked', at: '2026-11-25T08:00:00Z' }), event({ event: 'snapshot', at: '2026-11-25T08:00:00Z', result: liveData() })]
  errors = await open(page, 'live/', 'light', 768, stale)
  await expect(page.locator('[data-slot=updating]')).toBeVisible()
  stale.send(event({ event: 'error', source: 'github', error: { code: 'github_api_failed', message: 'GET search/issues: HTTP 502' } }))
  await expect(page.locator('[data-slot=updating]')).toHaveCount(0)
  await expect(page.locator('[data-slot=freshness]')).toContainText('Stale: over 5 minutes old')
  await expect(page.locator('[data-slot=runner-card]').first()).toBeVisible()
  await page.screenshot({ path: `${outDir}site-live-stale-light-768.png` })
  expect(errors).toEqual([])

  const unchecked = await mockWorker(page)
  unchecked.greeting = [event({ event: 'snapshot', at: new Date().toISOString(), result: liveData() })]
  errors = await open(page, 'live/', 'dark', 768, unchecked)
  await expect(page.locator('[data-slot=unconfirmed]')).toHaveText('Not confirmed by a GitHub check yet')
  expect(errors).toEqual([])
})

for (const theme of themes) {
  test(`live page updating old data, then current ${theme}`, async ({ page }) => {
    const worker = await mockWorker(page)
    const data = liveData()
    const none = { ...data, runners: { online: 0, total: 0, slots: [], queued: 0, running: 0 } }
    worker.greeting = [event({ event: 'checked', at: '2026-11-25T08:00:00Z' }), event({ event: 'snapshot', at: '2026-11-25T08:00:00Z', result: none })]
    for (const width of [390, ...widths]) {
      const errors = await open(page, 'live/', theme, width, worker)
      const status = page.locator('[data-slot=live-status] [role=status]')
      const capacity = page.locator('[data-slot=capacity]')
      await expect(status).toContainText('Updating: getting the current data…')
      await expect(status.getByText('Stale', { exact: false })).toBeHidden()
      await expect(capacity.locator('[data-slot=capacity-waiting]')).toHaveText('Waiting for the current data…')
      await expect(capacity.getByText('No station is online.')).toBeHidden()
      const below = () => page.locator('#live-repos').evaluate((h) => h.getBoundingClientRect().top + window.scrollY)
      await page.waitForTimeout(800)
      const top = await below()
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-live-updating-${theme}-${width}.png` })
      await capacity.screenshot({ path: `${outDir}site-live-updating-capacity-${theme}-${width}.png` })

      // A check that found nothing changed answers with checked alone.
      worker.send(event({ event: 'checked', at: new Date().toISOString() }))
      await expect(page.locator('[data-slot=updating]')).toHaveCount(0)
      await expect(page.locator('[data-slot=freshness]')).toContainText('Current')
      await expect(capacity.getByText('No station is online.')).toBeVisible()
      await expect(capacity.locator('[data-slot=capacity-waiting]')).toHaveCount(0)
      expect(await below()).toBe(top)
      await page.screenshot({ path: `${outDir}site-live-updated-current-${theme}-${width}.png` })
      expect(errors).toEqual([])
    }
  })
}

test('live page stops updating after a minute without an answer', async ({ page }) => {
  await page.clock.install()
  const worker = await mockWorker(page)
  worker.greeting = [event({ event: 'checked', at: '2026-11-25T08:00:00Z' }), event({ event: 'snapshot', at: '2026-11-25T08:00:00Z', result: liveData() })]
  const errors = await open(page, 'live/', 'dark', 1280, worker)
  await expect(page.locator('[data-slot=updating]')).toBeVisible()
  await page.clock.fastForward(61_000)
  await expect(page.locator('[data-slot=updating]')).toHaveCount(0)
  await expect(page.locator('[data-slot=freshness]')).toContainText('Stale: over 5 minutes old')
  await expect(page.locator('[data-slot=runner-card]').first()).toBeVisible()
  expect(errors).toEqual([])
})

test('home live summary links the Live page', async ({ page }) => {
  for (const theme of themes) {
    const errors = await open(page, './', theme, 375)
    const summary = page.locator('[data-slot=live-summary]')
    await summary.scrollIntoViewIfNeeded()
    await expect(summary.locator('[data-slot=summary-delivered] [data-slot=rolling-number]')).toHaveAttribute('data-value', '57')
    await expect(summary.locator('[data-slot=live-connection]')).toHaveText('Live')
    await summary.screenshot({ path: `${outDir}site-home-live-${theme}-375.png` })
    await summary.getByRole('link', { name: 'See the live view' }).click()
    await expect(page).toHaveURL(/^[^/]+\/\/[^/]+\/live\/$/)
    expect(errors).toEqual([])
  }
})

const article = 'https://tej.as/blog/ai-software-factories-were-a-mistake'
const nibfinRepos = ['nibfin-core', 'gh-nibfin', 'nibfin-e2e', 'nibfin-plugin']

test('home links its first terms to Key terms', async ({ page }) => {
  const errors = await open(page, './', 'dark', 1280)
  await expect(page.locator('.sl-markdown-content a[href$="how-it-works/#key-terms"]').first()).toBeVisible()
  expect(errors).toEqual([])
})

test('home reads in order: steps, why it does not run away, live, where next', async ({ page }) => {
  const errors = await open(page, './', 'dark', 1280)
  const content = page.locator('.sl-markdown-content')
  await expect(content.locator('h2')).toHaveText(['Three steps', 'Why it does not run away', 'Live on its own repositories', 'Where to go next'])
  await expect(content.locator('.home-step-cards article.card')).toHaveCount(3)
  await expect(content.locator('figure[data-slot=diagram]')).toHaveCount(0)
  const fold = content.locator('details')
  await expect(fold).toHaveCount(1)
  await expect(fold.locator('blockquote')).toHaveCount(5)
  await expect(content.locator('blockquote')).toHaveCount(5)
  // The sources show once the block is open.
  await fold.locator('> summary').click()
  await expect(fold).toContainText('Tejas Kumar')
  await expect(fold.getByRole('link', { name: 'AI Software Factories Were a Mistake: We’re Not There Yet' })).toHaveAttribute('href', article)
  await expect(fold.getByRole('link', { name: 'Internet Archive copy' })).toHaveAttribute('href', `https://web.archive.org/web/20261208103633/${article}`)
  for (const repo of nibfinRepos) {
    await expect(content.getByRole('link', { name: repo, exact: true })).toHaveAttribute('href', `https://github.com/taco3064/${repo}/issues`)
  }
  // Every internal link reaches a page and, when it has one, an anchor that exists.
  const anchors = await content.locator('a:not([href^="http"]):not([href^="#"])').evaluateAll((as) => as.map((a) => a.getAttribute('href')!))
  expect(anchors.length).toBeGreaterThan(0)
  for (const href of new Set(anchors)) {
    const [path, id] = href.split('#')
    await page.goto(path!)
    await expect(page.locator('main h1').first(), href).not.toHaveText('404')
    if (id) await expect(page.locator(`[id="${id}"]`), href).toHaveCount(1)
  }
  expect(errors).toEqual([])
})

test('home shows six answers without a click, each with its links', async ({ page }) => {
  for (const theme of themes) {
    for (const width of widths) {
      const errors = await open(page, './', theme, width)
      await expect(page.getByText(/whole project/).first()).toBeVisible()
      const cards = page.locator('.sl-markdown-content .home-problems article.card')
      await expect(cards).toHaveCount(6)
      for (let i = 0; i < 6; i++) {
        await expect(cards.nth(i).locator('.body')).toBeVisible()
        expect(await cards.nth(i).locator('a').count()).toBeGreaterThan(0)
      }
      await expect(cards.last().locator('a[href$="privacy/#what-the-worker-keeps"]')).toHaveCount(1)
      await expect(cards.last().locator('a[href$="how-it-works/security/#your-proposal-is-private"]')).toHaveCount(1)
      await expect(cards.locator('.title')).toHaveText([
        'State is what happened on GitHub',
        'Concurrent jobs and Blocked by cap the work',
        'Questions stay on the Issue with their context',
        'Verification is independent and follows the spec',
        'Every Issue traces to one spec source',
        'You stay in control',
      ])
      for (let i = 0; i < 5; i++) await expect(cards.nth(i).locator('.body')).toHaveText(/^Problem:/)
      await expect(page.getByText(/^Five things go wrong when many agents run at once/)).toHaveCount(1)
      await expectNoPageScroll(page)
      expect(errors).toEqual([])
    }
  }
})

test('in practice links to Home instead of repeating the problem cards, and to its evidence', async ({ page }) => {
  const errors = await open(page, 'in-practice/', 'dark', 1280)
  const content = page.locator('.sl-markdown-content')
  await expect(content.locator('article.card')).toHaveCount(0)
  await expect(content.locator('a[href$="/#why-it-does-not-run-away"]')).toHaveCount(1)
  await expect(content.getByRole('link', { name: /Upgrade cases/ })).toHaveAttribute('href', /\/upgrade-cases\/$/)
  const measured = content.getByRole('link', { name: /Measured results/ })
  await expect(measured).toHaveAttribute('href', /\/measured-results\/$/)
  await expect(measured).toContainText('2.8 times as many lines changed')
  await expect(content.getByRole('link', { name: /Live/ })).toHaveAttribute('href', /\/live\/$/)
  expect(errors).toEqual([])
})

test('in practice shows Nibfin results and one real case', async ({ page }) => {
  for (const theme of themes) {
    for (const width of widths) {
      const errors = await open(page, 'in-practice/', theme, width)
      const results = page.locator('[data-slot=practice-results]')
      await expect(results.locator('[data-slot=live-connection]')).toHaveText('Live')
      await expect(results.locator('[data-slot=practice-delivered] [data-slot=rolling-number]')).toHaveAttribute('data-value', '57')
      await expect(results.locator('[data-slot=practice-failures] [data-slot=rolling-number]')).toHaveAttribute('data-value', '5')
      await expect(results.locator('[data-slot=practice-break-rate]')).toContainText('8.8%')
      await expect(results.locator('[data-slot=practice-stuck] [data-slot=rolling-number]')).toHaveAttribute('data-value', '1')
      await expect(results.locator('[data-slot=practice-duplicates] [data-slot=rolling-number]')).toHaveAttribute('data-value', '2')
      await expect(results.locator('[data-slot=practice-duplicates-row] [data-slot=practice-delivered]')).toHaveCount(0)
      await expect(results.locator('[data-slot=practice-scope]')).toContainText('Since 21 Nov 2026 across nibfin-core, gh-nibfin, nibfin-e2e and nibfin-plugin')
      const steps = page.locator('[data-slot=self-repair-case] > li')
      await expect(steps).toHaveCount(7)
      const hrefs = await steps.locator('a').evaluateAll((as) => as.map((a) => (a as HTMLAnchorElement).href))
      expect(hrefs.length).toBeGreaterThanOrEqual(7)
      for (const href of hrefs) expect(href).toMatch(/^https:\/\/github\.com\/taco3064\//)
      await expectNoPageScroll(page)
      await page.screenshot({ path: `${outDir}site-in-practice-${theme}-${width}.png`, fullPage: true })
      expect(errors).toEqual([])
    }
  }
})

test('in practice shows not read yet when the Worker lacks the new counts', async ({ page }) => {
  const worker = await mockWorker(page)
  worker.greeting = [event({ event: 'checked', at: new Date().toISOString() }), event({ event: 'snapshot', at: '2026-11-25T08:00:00Z', result: withoutPracticeCounts(liveData()) })]
  const errors = await open(page, 'in-practice/', 'dark', 1280, worker)
  const results = page.locator('[data-slot=practice-results]')
  await expect(results.locator('[data-slot=practice-delivered] [data-slot=rolling-number]')).toHaveAttribute('data-value', '57')
  for (const slot of ['practice-failures', 'practice-stuck', 'practice-duplicates']) await expect(results.locator(`[data-slot=${slot}]`)).toContainText('Not read yet')
  await expect(results.locator('[data-slot=practice-break-rate]')).toContainText('—')
  expect(errors).toEqual([])
})

test('measured results names its repositories and derived ratios', async ({ page }) => {
  const errors = await open(page, 'measured-results/', 'dark', 1280)
  const content = page.locator('.sl-markdown-content')
  for (const repo of ['blueprint', ...nibfinRepos]) {
    await expect(content.getByRole('link', { name: repo === 'blueprint' ? 'taco3064/blueprint' : repo, exact: true })).toHaveAttribute('href', `https://github.com/taco3064/${repo}`)
  }
  await expect(content.locator('article.card').first()).toContainText('Lines changed per NT$1,000')
  const opening = (await content.locator('p').first().innerText()).replace(/\s+/g, ' ')
  expect(opening.indexOf('about 2.8 times')).toBeGreaterThanOrEqual(0)
  expect(opening.indexOf('about 2.8 times')).toBeLessThan(opening.indexOf('10 times'))
  expect(opening).toContain('different repositories and periods')
  expect(opening).toContain('smaller pull requests')
  await expect(content).toContainText('About 10 times')
  await expect(content).toContainText('About 2.8 times')
  await expect(content).toContainText('about 18 weeks')
  await expect(content).toContainText('about 6 weeks')
  await expect(content).toContainText('US$')
  await expect(content).toContainText('2026-12-10')
  await expect(content.getByRole('row', { name: /Pull requests per NT\$1,000/ })).toContainText('44')
  expect(errors).toEqual([])
})
