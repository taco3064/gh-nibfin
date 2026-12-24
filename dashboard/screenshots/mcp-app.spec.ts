import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { expect, test, type FrameLocator, type Page } from '@playwright/test'

import { app, delivered, deliveredCases, fits, longLabels, manualIssues, noCollisions, noOverflow, open, themes, url } from './mcp-app-fixtures'
import { buildCardStrings } from '../src/lib/card-strings'

import { outDir, widths } from './support'

// Screenshots and checks of the MCP App: the built single-file view in a
// harness host page that answers the tool calls with fictional results. The
// frame runs under the default policy of an MCP App (no connection, no
// outside font); nothing it asks for may be refused, and it makes no request.

const file = fileURLToPath(new URL('../.screenshots-dist/mcp-app/dashboard.html', import.meta.url))
// The chat of a phone can be narrower than the Dashboard's narrowest width.
const cardWidths = [320, ...widths]

async function shot(page: Page, name: string) {
  await page.screenshot({ path: `${outDir}mcp-app-${name}.png`, fullPage: true, animations: 'disabled' })
}

async function check(page: Page, frame: FrameLocator, name: string) {
  await noOverflow(frame)
  await fits(page, frame)
  await shot(page, name)
}

const frameHeight = (page: Page) => page.evaluate(() => (window as unknown as { nibfinHeights: number[] }).nibfinHeights.at(-1) ?? 0)

test.describe('the file', () => {
  test('declares its contract version and holds no Sentry', () => {
    const html = readFileSync(file, 'utf8')
    expect(html).toContain('<meta name="nibfin-mcp-app-contract" content="2">')
    expect(html.toLowerCase()).not.toContain('sentry')
    expect(html).not.toMatch(/<(script|link)[^>]+(src|href)=/)
  })

  test('lists its string table in the head as JSON', () => {
    const html = readFileSync(file, 'utf8')
    const head = html.slice(0, html.indexOf('</head>'))
    const tag = /<script type="application\/json" id="nibfin-mcp-app-strings">([\s\S]*?)<\/script>/.exec(head)
    expect(tag).not.toBeNull()
    const table = JSON.parse(tag![1]) as Record<string, string>
    const commands = JSON.parse(readFileSync(fileURLToPath(new URL('../src/app/data/commands.json', import.meta.url)), 'utf8'))
    expect(table).toEqual(buildCardStrings(commands))
  })
})

// A translation much longer than the English text, with a long unbroken word in
// every string: the cards still fit their frame and no control overflows,
// is clipped or overlaps its neighbor (Proposal R14.35).
const strings = (): Record<string, string> => {
  const html = readFileSync(file, 'utf8')
  return JSON.parse(/<script type="application\/json" id="nibfin-mcp-app-strings">([\s\S]*?)<\/script>/.exec(html)![1])
}

for (const width of [320, 1920]) {
  test.describe(`long translation at ${width}px`, () => {
    test.use({ viewport: { width, height: 900 } })

    async function holds(page: Page, frame: FrameLocator, name: string) {
      await noOverflow(frame)
      await fits(page, frame)
      expect(await noCollisions(frame)).toEqual([])
      await shot(page, `long-${name}-${width}`)
    }

    for (const [tool, args] of [
      ['view_person', {}],
      ['view_repo', { repo: app }],
      ['view_hosts', { org: 'acme' }],
    ] as const) {
      test(`status card of ${tool}`, async ({ page }) => {
        const labels = longLabels(strings())
        const { frame, seen } = await open(page, tool, { ...args, labels }, 'dark')
        await expect(frame.getByText(labels['badge.refreshOnly'])).toBeVisible()
        await holds(page, frame, tool)
        expect(seen.errors).toEqual([])
      })
    }

    test('delivered-trend card', async ({ page }) => {
      const labels = longLabels(strings())
      const { frame, seen } = await open(page, 'view_delivered', { org: 'acme', time_zone: 'Asia/Taipei', labels }, 'light', { delivered: 'many' })
      await holds(page, frame, 'delivered')
      expect(seen.errors).toEqual([])
    })

    test('Issue card with the answer: inputs, reply preview and read-back', async ({ page }) => {
      const labels = longLabels(strings())
      const { frame, seen } = await open(page, 'view_repo', { repo: app, labels }, 'dark')
      await frame.locator(`[data-open-issue="${url(app, 26)}"]`).click()
      await expect(frame.locator('[data-slot="operation-inline"]')).toBeVisible()
      await holds(page, frame, 'issue-inputs')
      await frame.locator('textarea').fill('Keep object storage.')
      await frame.getByRole('button', { name: labels['repair.previewReply'] }).click()
      await expect(frame.locator('[data-slot="operation-inline"][data-phase="preview"]')).toBeVisible()
      await holds(page, frame, 'issue-preview')
      await frame.getByRole('button', { name: labels['repair.sendReply'] }).click()
      await expect(frame.locator('[data-slot="operation-inline"][data-phase="finished"]')).toBeVisible()
      await holds(page, frame, 'issue-readback')
      // The translation is kept through Back and Refresh, and is never sent.
      await frame.getByRole('button', { name: labels['op.close'] }).click()
      await expect(frame.locator('[data-action="refresh"]')).toBeEnabled()
      await expect(frame.locator('[data-action="refresh"]')).toContainText(labels['app.refresh'])
      // The first call is the host's own opening call, which carries them.
      expect(seen.calls.slice(1).every((c) => !('labels' in c.args))).toBe(true)
      expect(seen.errors).toEqual([])
    })

    test('Issue cards without an answer', async ({ page }) => {
      const labels = longLabels(strings())
      const { frame } = await open(page, 'view_repo', { repo: app, labels }, 'light')
      for (const n of [27, 29, 30, 31]) {
        await frame.locator(`[data-open-issue="${url(app, n)}"]`).click()
        await holds(page, frame, `issue-${n}`)
        await frame.locator('[data-action="back"]').click()
      }
    })
  })
}

for (const theme of themes) {
  for (const width of cardWidths) {
    test.describe(`${theme} at ${width}px`, () => {
      test.use({ viewport: { width, height: 900 } })

      for (const [tool, args] of [
        ['view_person', {}],
        ['view_repo', { repo: app }],
        ['view_hosts', { org: 'acme' }],
      ] as const) {
        test(`status card of ${tool}`, async ({ page }) => {
          const { frame, seen } = await open(page, tool, args, theme)
          await expect(frame.getByText('Updates on Refresh')).toBeVisible()
          await expect(frame.locator('[role="tab"]')).toHaveCount(0)
          if (tool === 'view_hosts') {
            await expect(frame.locator('[data-open-issue]')).toHaveCount(0)
            await expect(frame.locator('[data-job]')).toHaveCount(2)
          } else {
            await expect(frame.locator('[data-open-issue]')).toHaveCount(5)
            await expect(frame.locator('[data-slot="more"]')).toContainText('1 more')
          }
          // Manual Issues are listed on the user's own card only.
          await expect(frame.locator('[data-manual-issue]')).toHaveCount(tool === 'view_person' ? manualIssues.length : 0)
          await check(page, frame, `${tool}-${theme}-${width}`)
          expect(seen.requests).toEqual([])
          expect(seen.errors).toEqual([])
          // The opening result was the first read: no tool was called again.
          expect(seen.calls.filter((c) => c.name === tool)).toHaveLength(1)
        })
      }

      for (const [state, number] of [
        ['choose', 26],
        ['act', 27],
        ['unread', 29],
        ['failed', 31],
        ['stopped', 30],
      ] as const) {
        test(`Issue card: ${state}`, async ({ page }) => {
          const { frame, seen } = await open(page, 'view_repo', { repo: app }, theme)
          await frame.locator(`[data-open-issue="${url(app, number)}"]`).click()
          await expect(frame.locator('[data-card="issue"]')).toBeVisible()
          await expect(frame.locator('[data-slot="operation-inline"]')).toHaveCount(state === 'choose' ? 1 : 0)
          if (state === 'choose') await expect(frame.locator('[data-option="1"] [role="radio"]')).toBeChecked()
          await expect(frame.locator('[data-run], [data-slot="run-legend"]')).toHaveCount(0)
          await check(page, frame, `issue-${state}-${theme}-${width}`)
          await frame.locator('[data-action="back"]').click()
          await expect(frame.locator('[data-card="status"]')).toBeVisible()
          await fits(page, frame)
          expect(seen.calls.filter((c) => c.name !== 'view_repo')).toEqual([])
          expect(seen.errors).toEqual([])
        })
      }

      for (const kind of deliveredCases) {
        test(`delivered-trend card: ${kind}`, async ({ page }) => {
          const args = { org: 'acme', time_zone: 'Asia/Taipei' }
          const { frame, seen } = await open(page, 'view_delivered', args, theme, { delivered: kind })
          const expected = delivered(kind)
          await expect(frame.locator('[data-card="delivered"]')).toBeVisible()
          await expect(frame.getByText('Updates on Refresh')).toBeVisible()
          await expect(frame.locator('[data-slot="delivered-period"]')).toContainText('Asia/Taipei')
          await expect(frame.locator('[data-slot="trend-day"]')).toHaveCount(expected.days.length)
          await expect(frame.locator('[data-slot="trend-incomplete"]')).toHaveCount(kind === 'incomplete' ? 2 : 0)
          await expect(frame.locator('[data-slot="delivered-legend"] li')).toHaveCount(Math.min(expected.repos.length, 6))
          // No column is wider than its share: nothing in it is clipped.
          const clipped = await frame.locator('[data-slot="trend-day"]').evaluateAll((days) =>
            days.flatMap((d) => [...d.querySelectorAll('span:not(.sr-only)')]).filter((s) => s.scrollWidth > s.clientWidth + 1 && s.clientWidth > 0).length,
          )
          expect(clipped).toBe(0)
          await check(page, frame, `delivered-${kind}-${theme}-${width}`)
          // The opening result was the only read; Refresh reads the same again.
          expect(seen.calls).toEqual([{ name: 'view_delivered', args }])
          await frame.locator('[data-action="refresh"]').click()
          await expect.poll(() => seen.calls).toEqual([{ name: 'view_delivered', args }, { name: 'view_delivered', args }])
          await expect(frame.locator('[data-action="refresh"]')).toBeEnabled()
          expect(seen.requests).toEqual([])
          expect(seen.errors).toEqual([])
        })
      }

      test('delivered-trend card: the focused day is detailed', async ({ page }) => {
        const { frame } = await open(page, 'view_delivered', {}, theme)
        const first = delivered('week').days[0]
        await frame.locator('[data-slot="trend-day"] button').first().focus()
        for (const r of first.repos) await expect(frame.locator('[data-slot="delivered-detail"]')).toContainText(`${r.repo} ${r.count}`)
        await check(page, frame, `delivered-focus-${theme}-${width}`)
      })

      test('Issue card: a choice without write permission', async ({ page }) => {
        const { frame } = await open(page, 'view_repo', { repo: app }, theme, { permission: 'TRIAGE' })
        await frame.locator(`[data-open-issue="${url(app, 26)}"]`).click()
        await expect(frame.locator('[data-slot="repair-read-only"]')).toBeVisible()
        await expect(frame.locator('[role="radio"], textarea')).toHaveCount(0)
        await check(page, frame, `issue-read-only-${theme}-${width}`)
      })

      test('answer with an option', async ({ page }) => {
        const { frame, seen } = await open(page, 'view_repo', { repo: app }, theme)
        await frame.locator(`[data-open-issue="${url(app, 26)}"]`).click()
        await frame.getByRole('button', { name: 'Submit' }).click()
        await expect(frame.locator('[data-slot="operation-inline"][data-phase="finished"]')).toBeVisible()
        await check(page, frame, `answer-option-done-${theme}-${width}`)
        await frame.getByRole('button', { name: 'Close' }).click()
        await expect(frame.locator('[data-slot="operation-inline"]')).toHaveCount(0)
        await expect(frame.locator('[data-action="refresh"]')).toBeEnabled()
        await check(page, frame, `answer-option-after-${theme}-${width}`)
        expect(seen.calls.map((c) => c.name)).toEqual(['view_repo', 'exclusion', 'exclusion', 'view_repo'])
        expect(seen.calls.at(-1)?.args).toEqual({ repo: app })
        expect(seen.requests).toEqual([])
        expect(seen.errors).toEqual([])
      })

      test('answer with a reply', async ({ page }) => {
        const { frame, seen } = await open(page, 'view_repo', { repo: app }, theme)
        await frame.locator(`[data-open-issue="${url(app, 26)}"]`).click()
        await frame.locator('textarea').fill('Keep object storage, but move the old attachments in a later Issue.')
        await frame.getByRole('button', { name: 'Preview reply' }).click()
        await expect(frame.locator('[data-slot="operation-inline"][data-phase="preview"]')).toBeVisible()
        await check(page, frame, `answer-reply-preview-${theme}-${width}`)
        // Nothing is written before the confirm.
        expect(seen.calls.filter((c) => c.args.yes)).toEqual([])
        await frame.getByRole('button', { name: 'Send reply' }).click()
        await expect(frame.locator('[data-slot="operation-inline"][data-phase="finished"]')).toBeVisible()
        await check(page, frame, `answer-reply-done-${theme}-${width}`)
        expect(seen.errors).toEqual([])
      })
    })
  }
}

test('the frame gets shorter after switching to a shorter card, and after a shorter read', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 900 })
  const { frame } = await open(page, 'view_repo', { repo: app }, 'dark')
  await fits(page, frame)
  await frame.locator(`[data-open-issue="${url(app, 26)}"]`).click()
  await fits(page, frame)
  const long = await frameHeight(page)
  await frame.locator('[data-action="back"]').click()
  await frame.locator(`[data-open-issue="${url(app, 30)}"]`).click()
  await expect.poll(() => frameHeight(page)).toBeLessThan(long)
  await fits(page, frame)
})

test('a short status card leaves no blank space below it', async ({ page }) => {
  const { frame } = await open(page, 'view_repo', { repo: app }, 'light', { short: true })
  await fits(page, frame)
  expect(await frameHeight(page)).toBeLessThan(900)
  await shot(page, 'short-light-1280')
})

test('a manual Issue opens its GitHub page through the host, without an Issue card', async ({ page }) => {
  const { frame, seen } = await open(page, 'view_person', {}, 'dark')
  await frame.locator(`[data-manual-issue="${manualIssues[0].url}"]`).click()
  const opened = await page.evaluate(() => (window as unknown as { nibfinOpenedLinks: string[] }).nibfinOpenedLinks)
  expect(opened).toEqual([manualIssues[0].url])
  await expect(frame.locator('[data-card="status"]')).toBeVisible()
  await expect(frame.locator('[data-card="issue"]')).toHaveCount(0)
  expect(seen.errors).toEqual([])
})

test('a link opens through the host, not by navigation', async ({ page }) => {
  const { frame } = await open(page, 'view_repo', { repo: app }, 'dark')
  await frame.locator(`[data-open-issue="${url(app, 26)}"]`).click()
  await frame.locator('h2 a[href^="https://github.com/"]').click()
  const opened = await page.evaluate(() => (window as unknown as { nibfinOpenedLinks: string[] }).nibfinOpenedLinks)
  expect(opened[0]).toBe(url(app, 26))
})
