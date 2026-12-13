import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { expect, test, type FrameLocator, type Page } from '@playwright/test'

import { outDir, widths } from './support'

// Screenshots and checks of the MCP App: the built single-file view in a
// harness host page that answers the tool calls with fictional results. The
// frame runs under the default policy of an MCP App (no connection, no
// outside font); nothing it asks for may be refused, and it makes no request.

const file = fileURLToPath(new URL('../.screenshots-dist/mcp-app/dashboard.html', import.meta.url))
const themes = ['dark', 'light'] as const
// The chat of a phone can be narrower than the Dashboard's narrowest width.
const cardWidths = [320, ...widths]

const url = (repo: string, n: number) => `https://github.com/${repo}/issues/${n}`
const done = (stage: string, result: string, at: string) => ({ stage, state: 'done', result, host: 'octo-laptop', startedAt: at, endedAt: at })

function issue(repo: string, number: number, title: string, over: Record<string, unknown> = {}) {
  return {
    number,
    title,
    url: url(repo, number),
    labels: ['scope', 'shaped'],
    pause: false,
    pending: false,
    createdAt: '2026-11-02T09:00:00Z',
    blockedBy: [],
    jobs: [done('shape', 'success', '2026-11-20T08:00:00Z'), done('deliver', 'success', '2026-11-20T09:00:00Z')],
    ...over,
  }
}

const pending = (repo: string, n: number, repair: Record<string, unknown>) => ({
  pending: true,
  labels: ['scope', 'shaped', 'pending'],
  pendingComment: `${url(repo, n)}#issuecomment-1`,
  repair: { record: `${url(repo, n)}#issuecomment-2`, ...repair },
})

const choose = {
  state: 'choose',
  reason: 'The Issue asks for two storage backends; pick one.',
  category: 'Unclear requirement',
  options: [
    { number: 1, title: 'Keep object storage', consequence: 'Deliver goes on as shaped.', issueChange: 'none', recommended: true },
    { number: 2, title: 'Use the database', consequence: 'Shape runs again.', issueChange: 'adds a storage clause', recommended: false },
  ],
}

const app = 'acme/app'
const issues = [
  issue(app, 26, 'Pick the storage backend for uploaded attachments of the public pages', pending(app, 26, choose)),
  issue(app, 27, 'Rotate the signing keys', pending(app, 27, {
    state: 'act',
    reason: 'The deploy credential has expired.',
    advice: 'Create a new credential and store it in the repository secrets.',
    steps: [{ text: 'Create the credential.', link: 'https://github.com/acme/app/settings' }, { text: 'Check it.', command: 'gh secret list' }],
  })),
  issue(app, 28, 'Retry the flaky upload test', pending(app, 28, { state: 'repairing', reason: 'The CI run failed once.', done: 'Nibfin runs the check again.' })),
  issue(app, 29, 'Show the reason when a record is not read', { pending: true, labels: ['scope', 'pending'], pendingCommentError: { code: 'GITHUB_UNAVAILABLE', message: 'GitHub did not answer' } }),
  // Needs the user because it is paused, not because its newest Job stopped as
  // the Issue closed.
  issue(app, 30, 'Pause the nightly import', { pause: true, jobs: [done('deliver', 'ISSUE_CLOSED', '2026-11-22T09:00:00Z')] }),
  issue(app, 31, 'Export the report as CSV', { jobs: [done('deliver', 'CI_FAILED', '2026-11-21T09:00:00Z')], blockedBy: [{ repo: app, number: 30, title: 'Pause the nightly import', state: 'OPEN', url: url(app, 30) }] }),
  issue(app, 32, 'Add a dark theme to the invoice page'),
]
const latestRun: Record<number, string> = { 30: 'stopped', 31: 'failed', 32: 'failed' }
const summaryOf = (repo: string, list: ReturnType<typeof issue>[]) => ({
  open: list.length + 3,
  stages: { shape: 3, deliver: list.length - 1, done: 1 },
  issues: list.map((i) => ({ repo, number: i.number, latestRun: latestRun[i.number] ?? 'succeeded', openBlockers: 0, blockedByComplete: true })),
})

const queue = { queued: 1, running: 1, hostsOnline: 1, hostsTotal: 2, shared: { total: 4, busy: 1 } }
const liveJobs = [
  { repo: app, issue: 31, stage: 'deliver', state: 'queued', waiting: 'NO_FREE_SLOT' },
  { repo: app, issue: 31, stage: 'shape', state: 'running', host: 'octo-laptop' },
]

// The delivered-trend answers, by the fictional case.
const deliveredCases = ['week', 'day', 'fortnight', 'incomplete', 'many'] as const
type DeliveredCase = (typeof deliveredCases)[number]

function delivered(kind: DeliveredCase) {
  const length = kind === 'day' ? 1 : kind === 'fortnight' || kind === 'many' ? 14 : 7
  const names = kind === 'many' ? ['app', 'api', 'web', 'docs', 'cli', 'infra', 'design-system', 'billing'] : ['app', 'api', 'web']
  const why = [{ code: 'RATE_LIMITED', message: 'GitHub rate limit reached' }]
  const incomplete = (i: number) => kind === 'incomplete' && i < 2
  const days = Array.from({ length }, (_, i) => {
    const repos = names
      .map((n, r) => ({ repo: `acme/${n}`, count: kind === 'many' ? ((i + r) % 4) + (r < 2 ? 6 : 0) : Math.max(0, ((i * 5 + r * 3) % 9) - 2) }))
      .filter((r) => r.count > 0)
    return {
      date: new Date(Date.UTC(2026, 11, 14 - length + i)).toISOString().slice(0, 10),
      total: repos.reduce((n, r) => n + r.count, 0),
      repos,
      complete: !incomplete(i),
      ...(incomplete(i) ? { incomplete: why } : {}),
    }
  })
  const totals = names.map((n) => ({ repo: `acme/${n}`, total: days.flatMap((d) => d.repos).filter((r) => r.repo === `acme/${n}`).reduce((s, r) => s + r.count, 0) }))
  return {
    from: `${days[0].date}T00:00:00.000Z`,
    to: `${days.at(-1)!.date}T23:59:59.999Z`,
    time_zone: 'Asia/Taipei',
    scope: { org: 'acme' },
    total: days.reduce((n, d) => n + d.total, 0),
    repos: totals.filter((r) => r.total > 0).sort((a, b) => a.repo.localeCompare(b.repo)),
    days,
    complete: kind !== 'incomplete',
  }
}

interface Options {
  permission?: string
  // short is a repository with one Issue only.
  short?: boolean
  delivered?: DeliveredCase
}

// worker is the fictional Worker: the result of each tool the view calls. An
// answered Issue loses its pending.
function worker(options: Options) {
  let listed = options.short ? issues.slice(4, 5) : issues
  let answered: string | undefined
  return (name: string, args: Record<string, unknown>) => {
    const ok = (structuredContent: unknown) => ({ structuredContent })
    switch (name) {
      case 'view_person':
        return ok({
          user: 'octo-dev',
          repos: [{ repo: app, permission: options.permission ?? 'WRITE', issues: listed }],
          liveJobs,
          truncated: false,
          summary: { ...summaryOf(app, listed), stations: { busy: 1, total: 4 } },
        })
      case 'view_repo':
        return ok({ repo: args.repo, issues: listed, permission: options.permission ?? 'WRITE', liveJobs, summary: summaryOf(app, listed), health: { worker: { answered: true, queue } } })
      case 'view_hosts':
        return ok({ owner: 'acme', installation: 2, queue, jobs: liveJobs })
      case 'view_delivered':
        return ok(delivered(options.delivered ?? 'week'))
      case 'exclusion':
        if (args.yes) {
          listed = listed.map((i) => (i.number === 26 ? issue(app, 26, i.title) : i))
          return ok({ read_back: { decision: { confirmed: true }, labels: { confirmed: true, remaining: [] } } })
        }
        answered = args.reply === undefined ? `option ${String(args.option)}` : String(args.reply)
        return ok({
          ref: 'ref-1',
          changes: [
            { item: 'decision', current: 'nobody has answered', after: 'answered by octo-dev', comment: answered, no_change: false },
            { item: 'pending', current: 'present', after: 'removed', no_change: false },
          ],
        })
      default:
        return { isError: true, structuredContent: { code: 'UNKNOWN_TOOL', message: name } }
    }
  }
}

interface Opened {
  calls: { name: string; args: Record<string, unknown> }[]
  requests: string[]
  errors: string[]
}

// open loads the harness with the view opened by tool and returns its frame.
async function open(page: Page, tool: string, args: Record<string, unknown>, theme: (typeof themes)[number], options: Options = {}): Promise<{ frame: FrameLocator; seen: Opened }> {
  const seen: Opened = { calls: [], requests: [], errors: [] }
  const answer = worker(options)
  await page.exposeFunction('nibfinToolCall', (call: { name: string; arguments: Record<string, unknown> }) => {
    seen.calls.push({ name: call.name, args: call.arguments })
    return answer(call.name, call.arguments)
  })
  page.on('console', (m) => m.type() === 'error' && seen.errors.push(m.text()))
  page.on('pageerror', (e) => seen.errors.push(String(e)))
  // The frame is a srcdoc page: any request it makes is not about:srcdoc.
  page.on('request', (r) => {
    if (r.frame().url() === 'about:srcdoc' && /^https?:/.test(r.url())) seen.requests.push(r.url())
  })
  await page.goto(`/mcp-host.html?tool=${tool}&args=${encodeURIComponent(JSON.stringify(args))}&theme=${theme}`)
  const frame = page.frameLocator('iframe')
  await frame.locator('[data-card]').waitFor()
  return { frame, seen }
}

async function shot(page: Page, name: string) {
  await page.screenshot({ path: `${outDir}mcp-app-${name}.png`, fullPage: true, animations: 'disabled' })
}

// noOverflow checks that the frame has no horizontal page scroll.
async function noOverflow(frame: FrameLocator) {
  const wide = await frame.locator('body').evaluate((b) => document.documentElement.scrollWidth - document.documentElement.clientWidth || b.scrollWidth - b.clientWidth)
  expect(wide).toBeLessThanOrEqual(0)
}

// fits checks that the frame has the height of its content: nothing is cut
// off and no blank space is left below.
async function fits(page: Page, frame: FrameLocator) {
  await expect
    .poll(async () => {
      const content = await frame.locator('#root').evaluate((r) => r.getBoundingClientRect().height)
      const height = await page.locator('iframe').evaluate((f) => f.getBoundingClientRect().height)
      return Math.abs(height - content)
    })
    .toBeLessThanOrEqual(1)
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
})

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
          // Run bars always come with the legend that names their colors.
          const bars = await frame.locator('[data-run]').count()
          await expect(frame.locator('[data-slot="run-legend"]')).toHaveCount(bars > 0 ? 1 : 0)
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

test('a link opens through the host, not by navigation', async ({ page }) => {
  const { frame } = await open(page, 'view_repo', { repo: app }, 'dark')
  await frame.locator(`[data-open-issue="${url(app, 26)}"]`).click()
  await frame.locator('h2 a[href^="https://github.com/"]').click()
  const opened = await page.evaluate(() => (window as unknown as { nibfinOpenedLinks: string[] }).nibfinOpenedLinks)
  expect(opened[0]).toBe(url(app, 26))
})
