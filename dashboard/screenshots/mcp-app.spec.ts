import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { expect, test, type FrameLocator, type Page } from '@playwright/test'

import { repos } from './person-fixtures'
import { platform } from './repo-fixtures'
import { outDir, widths } from './support'
import { records, workerURL } from './worker-fixtures'

// Screenshots and checks of the MCP App (#669): the built single-file view in
// a harness host page that answers the tool calls with fictional results. The
// frame runs under the default policy of an MCP App (no connection, no
// outside font); nothing it asks for may be refused, and it makes no request.

const file = fileURLToPath(new URL('../.screenshots-dist/mcp-app/dashboard.html', import.meta.url))
const themes = ['dark', 'light'] as const
const hash = 'a'.repeat(64)
const error = (code: string, message: string) => ({ code, message })

const queue = { queued: 1, running: 1, hostsOnline: 1, hostsTotal: 2, shared: { total: 4, busy: 1 } }
const ok = (structuredContent: unknown) => ({ structuredContent })
const bad = (code: string, message: string) => ({ isError: true, structuredContent: { code, message } })

const step = (id: string, action: string, target: string, current: string, next: string, noChange = false) => ({ id, action, target, current, next, noChange })

// small is a repository with one Issue that waits for a person's choice.
const small = [
  {
    number: 26,
    title: 'Pick the storage backend',
    url: 'https://github.com/acme/small/issues/26',
    labels: ['scope', 'shaped', 'pending'],
    pause: false,
    pending: true,
    pendingComment: 'https://github.com/acme/small/issues/26#issuecomment-1',
    repair: {
      state: 'choose',
      reason: 'The Issue asks for two storage backends; pick one.',
      category: 'Unclear requirement',
      record: 'https://github.com/acme/small/issues/26#issuecomment-2',
      options: [
        { number: 1, title: 'Keep object storage', consequence: 'Deliver goes on as shaped.', issueChange: 'none', recommended: true },
        { number: 2, title: 'Use the database', consequence: 'Shape runs again.', issueChange: 'adds a storage clause', recommended: false },
      ],
    },
    createdAt: '2026-11-02T09:00:00Z',
    blockedBy: [],
    runs: null,
    jobs: [],
  },
]

// answer is the fictional Worker: the result of each tool the view calls.
function answer(name: string, args: Record<string, unknown>) {
  switch (name) {
    case 'view_person':
      return ok({ user: 'octo-dev', repos, liveJobs: [{ repo: 'acme/app', issue: 102, stage: 'deliver', state: 'queued', waiting: 'NO_FREE_SLOT' }], truncated: false })
    case 'whoami':
      return ok({
        login: 'octo-dev',
        installations: [
          { id: 1, account: { login: 'octo-dev', type: 'User' } },
          { id: 2, account: { login: 'acme', type: 'Organization' } },
        ],
      })
    case 'view_hosts':
      return ok({
        url: workerURL,
        installation: args.org === 'acme' ? 2 : 1,
        owner: args.org ?? 'octo-dev',
        ownerType: args.org === 'acme' ? 'Organization' : 'User',
        queue,
        hosts: [{ name: 'octo-laptop', login: 'octo-dev', online: true, slots: { claude: 2 }, shared: { total: 4, busy: 1 }, busy: 1 }],
        jobs: [{ repo: 'acme/app', issue: 101, stage: 'deliver', state: 'running', host: 'octo-laptop', online: true }],
        records,
        repos: null,
        reposError: error('REPOS_NOT_READ', 'the Worker does not list registrations'),
      })
    case 'view_repo':
      return ok({
        repo: args.repo,
        issues: args.repo === 'acme/small' ? small : platform,
        permission: 'WRITE',
        liveJobs: [],
        lastJob: records[0],
        health: { runs: 'success', worker: { answered: true, queue } },
      })
    case 'init':
      if (args.hash) return ok({ apply: { state: 'applied', steps: [{ id: 'registration', done: true }] }, readback: { state: 'ok', steps: [{ id: 'registration', confirmed: true }] } })
      return ok({
        state: 'planned',
        hash,
        stations: 0,
        steps: [step('registration', 'register', 'acme/app', 'not registered', 'registered by octo-dev'), step('label:scope', 'create label', 'scope', 'present', 'present', true)],
        notes: ['Nothing is written before you confirm.'],
      })
    case 'exclusion':
      if (args.yes) return ok({ read_back: { decision: { confirmed: true }, labels: { confirmed: true, remaining: [] } } })
      return ok({
        ref: 'ref-1',
        changes: [
          { item: 'decision', current: 'nobody has answered', after: `option ${String(args.option)} by octo-dev`, comment: `option ${String(args.option)}`, no_change: false },
          { item: 'pending', current: 'present', after: 'removed', no_change: false },
        ],
      })
    case 'station_revoke':
      if (args.yes) return ok({ state: 'revoked', host: args.host, still_listed: false })
      return ok({ host: { name: 'octo-laptop' }, preview: 'Revoking this station stops its key at once and puts its unfinished jobs back into the queue.' })
    case 'station_code':
      return args.yes ? ok({ code: 'ABCD-EFGH', expires_at: 'in one hour' }) : ok({ installation: { id: 1, account: 'octo-dev' }, preview: 'A one-time registration code will be created.' })
    case 'setup':
      return ok({ install_url: 'https://github.com/apps/nibfin/installations/new', installed: true })
    default:
      return bad('UNKNOWN_TOOL', name)
  }
}

interface Opened {
  calls: string[]
  requests: string[]
  errors: string[]
}

// open loads the harness with the view opened by tool and returns its frame.
async function open(page: Page, tool: string, args: Record<string, unknown>, theme: (typeof themes)[number], fixed = false): Promise<{ frame: FrameLocator; seen: Opened }> {
  const seen: Opened = { calls: [], requests: [], errors: [] }
  await page.exposeFunction('nibfinToolCall', (call: { name: string; arguments: Record<string, unknown> }) => {
    seen.calls.push(call.name)
    return answer(call.name, call.arguments)
  })
  page.on('console', (m) => m.type() === 'error' && seen.errors.push(m.text()))
  page.on('pageerror', (e) => seen.errors.push(String(e)))
  // The frame is a srcdoc page: any request it makes is not about:srcdoc.
  page.on('request', (r) => {
    if (r.frame().url() === 'about:srcdoc' && /^https?:/.test(r.url())) seen.requests.push(r.url())
  })
  await page.goto(`/mcp-host.html?tool=${tool}&args=${encodeURIComponent(JSON.stringify(args))}&theme=${theme}${fixed ? '&fixed=1' : ''}`)
  const frame = page.frameLocator('iframe')
  await frame.locator('[data-action="refresh"]').waitFor()
  return { frame, seen }
}

async function shot(page: Page, name: string) {
  await page.screenshot({ path: `${outDir}mcp-app-${name}.png`, fullPage: true })
}

// noOverflow checks that the frame has no horizontal page scroll.
async function noOverflow(frame: FrameLocator) {
  const wide = await frame.locator('body').evaluate((b) => document.documentElement.scrollWidth - document.documentElement.clientWidth || b.scrollWidth - b.clientWidth)
  expect(wide).toBeLessThanOrEqual(0)
}

test.describe('the file', () => {
  test('declares its contract version and holds no Sentry', () => {
    const html = readFileSync(file, 'utf8')
    expect(html).toContain('<meta name="nibfin-mcp-app-contract" content="1">')
    expect(html.toLowerCase()).not.toContain('sentry')
    expect(html).not.toMatch(/<(script|link)[^>]+(src|href)=/)
  })
})

for (const theme of themes) {
  for (const width of widths) {
    test.describe(`${theme} at ${width}px`, () => {
      test.use({ viewport: { width, height: 900 } })

      test('person view', async ({ page }) => {
        const { frame, seen } = await open(page, 'view_person', {}, theme)
        await expect(frame.locator('[data-slot="repo-group"], [data-tile="issues"]').first()).toBeVisible()
        await expect(frame.getByText('Updates on Refresh')).toBeVisible()
        // No memory or station tile, no log, no theme control.
        await expect(frame.locator('[data-tile="station"]')).toHaveCount(0)
        await expect(frame.locator('[data-action="open-log"]')).toHaveCount(0)
        await noOverflow(frame)
        await shot(page, `person-${theme}-${width}`)
        expect(seen.requests).toEqual([])
        expect(seen.errors).toEqual([])
        expect(seen.calls.filter((c) => c === 'view_person')).toHaveLength(1)
      })

      test('repo view opened by view_repo', async ({ page }) => {
        const { frame, seen } = await open(page, 'view_repo', { repo: 'acme/platform' }, theme)
        await expect(frame.locator('[data-slot="health"]')).toBeVisible()
        await expect(frame.locator('[data-slot="image"]')).toHaveCount(0)
        await expect(frame.locator('[data-slot="nibfin-run"]')).toBeVisible()
        await noOverflow(frame)
        await page.waitForTimeout(300)
        await shot(page, `repo-${theme}-${width}`)
        expect(seen.requests).toEqual([])
        expect(seen.errors).toEqual([])
        // The opening result seeded the read: view_repo was not called again.
        expect(seen.calls.filter((c) => c === 'view_repo')).toHaveLength(1)
      })

      test('Station view opened by view_hosts', async ({ page }) => {
        const { frame, seen } = await open(page, 'view_hosts', { org: 'octo-dev' }, theme)
        await expect(frame.locator('[data-card="worker"]').first()).toBeVisible()
        await expect(frame.locator('[data-card="upgrade"]')).toHaveCount(0)
        await expect(frame.locator('[data-slot="records"]').first()).toBeVisible()
        await noOverflow(frame)
        await shot(page, `station-${theme}-${width}`)
        expect(seen.requests).toEqual([])
        expect(seen.errors).toEqual([])
      })

      // The dialogs are captured at a phone and a desktop width.
      const dialogs = width === 375 || width === 1280 ? test : test.skip

      dialogs('init dialog: preview, confirm, read-back', async ({ page }) => {
        const { frame, seen } = await open(page, 'view_repo', { repo: 'acme/platform' }, theme, true)
        await frame.locator('[data-action="init"]').click()
        await frame.locator('[role="dialog"] input').first().fill('acme/app')
        await frame.getByRole('button', { name: /preview/i }).click()
        await expect(frame.locator('[role="dialog"][data-phase="preview"]')).toBeVisible()
        await shot(page, `init-preview-${theme}-${width}`)
        await frame.getByRole('button', { name: /^apply|confirm/i }).first().click()
        await expect(frame.locator('[role="dialog"][data-phase="finished"]')).toBeVisible()
        await shot(page, `init-done-${theme}-${width}`)
        expect(seen.calls).toContain('init')
        expect(seen.requests).toEqual([])
        expect(seen.errors).toEqual([])
      })

      dialogs('exclusion dialog: an option answer', async ({ page }) => {
        const { frame, seen } = await open(page, 'view_repo', { repo: 'acme/small' }, theme, true)
        await frame.locator('[data-action="repair"]').first().click()
        await expect(frame.locator('[role="dialog"]')).toBeVisible()
        await shot(page, `exclusion-${theme}-${width}`)
        await frame.getByRole('button', { name: /^submit/i }).first().click()
        await expect(frame.locator('[role="dialog"][data-phase="finished"]')).toBeVisible()
        await shot(page, `exclusion-done-${theme}-${width}`)
        expect(seen.calls).toContain('exclusion')
        expect(seen.errors).toEqual([])
      })

      dialogs('station revoke dialog', async ({ page }) => {
        const { frame, seen } = await open(page, 'view_hosts', { org: 'octo-dev' }, theme, true)
        await frame.locator('[data-open="station-revoke"]').first().click()
        await frame.locator('[role="dialog"] input').first().fill('1:octo-laptop')
        await frame.getByRole('button', { name: /preview/i }).click()
        await expect(frame.locator('[role="dialog"][data-phase="preview"]')).toBeVisible()
        await shot(page, `revoke-preview-${theme}-${width}`)
        expect(seen.calls).toContain('station_revoke')
        expect(seen.errors).toEqual([])
      })
    })
  }
}

test('a link opens through the host, not by navigation', async ({ page }) => {
  const { frame } = await open(page, 'view_person', {}, 'dark')
  await frame.locator('a[href^="https://github.com/"]').first().click()
  const opened = await page.evaluate(() => (window as unknown as { nibfinOpenedLinks: string[] }).nibfinOpenedLinks)
  expect(opened[0]).toMatch(/^https:\/\/github\.com\//)
})
