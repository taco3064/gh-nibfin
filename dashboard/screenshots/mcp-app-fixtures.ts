import { expect, type FrameLocator, type Page } from '@playwright/test'

// The fictional Worker and the harness host page of the MCP App specs: the
// results of each tool the view calls (the repository acme/app of user
// octo-dev on host octo-laptop), and the helpers that open a card in the host
// page and check that its frame fits. mcp-app.spec.ts checks the cards with
// them; docs-cards.spec.ts writes the website's card images from the same data.

export const themes = ['dark', 'light'] as const

export const url = (repo: string, n: number) => `https://github.com/${repo}/issues/${n}`
export const done = (stage: string, result: string, at: string) => ({ stage, state: 'done', result, host: 'octo-laptop', startedAt: at, endedAt: at })

export function issue(repo: string, number: number, title: string, over: Record<string, unknown> = {}) {
  return {
    number,
    title,
    url: url(repo, number),
    labels: ['scope', 'shaped'],
    pause: false,
    pending: false,
    createdAt: '2026-11-02T09:00:00Z',
    blockedBy: [],
    jobs: [done('deliver', 'success', '2026-11-20T09:00:00Z')],
    ...over,
  }
}

export const pending = (repo: string, n: number, repair: Record<string, unknown>) => ({
  pending: true,
  labels: ['scope', 'shaped', 'pending'],
  pendingComment: `${url(repo, n)}#issuecomment-1`,
  repair: { record: `${url(repo, n)}#issuecomment-2`, ...repair },
})

export const choose = {
  state: 'choose',
  reason: 'The Issue asks for two storage backends; pick one.',
  category: 'Unclear requirement',
  options: [
    { number: 1, title: 'Keep object storage', consequence: 'Deliver goes on as shaped.', issueChange: 'none', recommended: true },
    { number: 2, title: 'Use the database', consequence: 'Shape runs again.', issueChange: 'adds a storage clause', recommended: false },
  ],
}

export const app = 'acme/app'
export const issues = [
  issue(app, 26, 'Pick the storage backend for uploaded attachments of the public pages', pending(app, 26, choose)),
  issue(app, 27, 'Rotate the signing keys', pending(app, 27, {
    state: 'act',
    reason: 'The deploy credential has expired.',
    advice: 'Create a new credential and store it in the repository secrets.',
    steps: [{ text: 'Create the credential.', link: 'https://github.com/acme/app/settings' }, { text: 'Check it.', command: 'gh secret list' }],
  })),
  issue(app, 28, 'Retry the flaky upload test', pending(app, 28, { state: 'repairing', reason: 'The CI run failed once.', done: 'Nibfin runs the check again.' })),
  issue(app, 29, 'Show the reason when a record is not read', { pending: true, labels: ['scope', 'pending'], pendingCommentError: { code: 'GITHUB_UNAVAILABLE', message: 'GitHub did not answer' } }),
  // Listed because it is paused, not because its newest Job stopped as the
  // Issue closed.
  issue(app, 30, 'Pause the nightly import', { pause: true, jobs: [done('deliver', 'ISSUE_CLOSED', '2026-11-22T09:00:00Z')] }),
  issue(app, 31, 'Export the report as CSV', { jobs: [done('deliver', 'CI_FAILED', '2026-11-21T09:00:00Z')], blockedBy: [{ repo: app, number: 30, title: 'Pause the nightly import', state: 'OPEN', url: url(app, 30) }] }),
  issue(app, 32, 'Add a dark theme to the invoice page', { pause: true }),
]
// The user's manual Issues, ready ones first as the Worker orders them.
const manual = (n: number, title: string, openBlockers: number, blocking: number) => ({
  repo: app,
  number: n,
  title,
  url: url(app, n),
  labels: [],
  pause: false,
  pending: false,
  openBlockers,
  blocking,
  ready: openBlockers === 0,
})
export const manualIssues = [
  manual(40, 'Add the payment provider secret to the repository', 0, 2),
  manual(41, 'Approve the new privacy wording', 0, 1),
  manual(42, 'Point the domain at the new host', 1, 3),
]
const latestRun: Record<number, string> = { 30: 'stopped', 31: 'failed' }
export const summaryOf = (repo: string, list: ReturnType<typeof issue>[]) => ({
  open: list.length + 3,
  stages: { shape: 3, deliver: list.length - 1, done: 1 },
  issues: list.map((i) => ({ repo, number: i.number, latestRun: latestRun[i.number] ?? 'succeeded', openBlockers: 0, blockedByComplete: true })),
})

export const queue = { queued: 1, running: 1, hostsOnline: 1, hostsTotal: 2, shared: { total: 4, busy: 1 } }
export const liveJobs = [
  { repo: app, issue: 31, stage: 'deliver', state: 'queued', waiting: 'NO_FREE_SLOT' },
  { repo: app, issue: 31, stage: 'shape', state: 'running', host: 'octo-laptop' },
]

// The delivered-trend answers, by the fictional case.
export const deliveredCases = ['week', 'day', 'fortnight', 'incomplete', 'many'] as const
export type DeliveredCase = (typeof deliveredCases)[number]

export function delivered(kind: DeliveredCase) {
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

export interface Options {
  permission?: string
  // short is a repository with one Issue only.
  short?: boolean
  delivered?: DeliveredCase
  // shared makes the station's places shared with another account and adds a
  // job that waits for a free place on it.
  shared?: boolean
}

// longStation is a station's name with no place to break it.
export const longStation = 'build-workstation-in-the-second-floor-meeting-room-x64'
const fullJob = { repo: app, issue: 27, stage: 'deliver', state: 'queued', waiting: 'STATION_FULL', station: longStation }

// worker is the fictional Worker: the result of each tool the view calls. An
// answered Issue loses its pending.
export function worker(options: Options) {
  let listed = options.short ? issues.slice(4, 5) : issues
  let answered: string | undefined
  // The shared variant only adds to the answers, so the website's card images,
  // made without it, stay as they are.
  const sharing = options.shared ? { sharesPlaces: true } : {}
  const jobs = options.shared ? [fullJob, ...liveJobs] : liveJobs
  const counts = { ...queue, ...sharing }
  const hosts = [{ name: longStation, online: true, shared: { total: 4, busy: 3 }, jobLimit: 5, ...sharing }]
  return (name: string, args: Record<string, unknown>) => {
    const ok = (structuredContent: unknown) => ({ structuredContent })
    switch (name) {
      case 'view_person':
        return ok({
          user: 'octo-dev',
          repos: [{ repo: app, permission: options.permission ?? 'WRITE', issues: listed }],
          liveJobs: jobs,
          truncated: false,
          manualIssues,
          manualIssuesTruncated: false,
          summary: { ...summaryOf(app, listed), stations: { busy: 1, total: 4, ...sharing } },
        })
      case 'view_repo':
        return ok({ repo: args.repo, issues: listed, permission: options.permission ?? 'WRITE', liveJobs: jobs, summary: summaryOf(app, listed), health: { worker: { answered: true, queue: counts } } })
      case 'view_hosts':
        return ok({ owner: 'acme', installation: 2, queue: counts, jobs, ...(options.shared ? { hosts } : {}) })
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

export interface Opened {
  calls: { name: string; args: Record<string, unknown> }[]
  requests: string[]
  errors: string[]
}

// open loads the harness with the view opened by tool and returns its frame.
export async function open(page: Page, tool: string, args: Record<string, unknown>, theme: (typeof themes)[number], options: Options = {}): Promise<{ frame: FrameLocator; seen: Opened }> {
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
  // A long argument, such as a translation of every string, does not fit in
  // a URL: the host page reads it from the page's own variable instead.
  const json = JSON.stringify(args)
  if (json.length > 2000) await page.addInitScript((a) => ((window as unknown as { nibfinArgs: unknown }).nibfinArgs = a), args)
  await page.goto(`/mcp-host.html?tool=${tool}&args=${json.length > 2000 ? '{}' : encodeURIComponent(json)}&theme=${theme}`)
  const frame = page.frameLocator('iframe')
  await frame.locator('[data-card]').waitFor()
  return { frame, seen }
}

// noOverflow checks that the frame has no horizontal page scroll.
export async function noOverflow(frame: FrameLocator) {
  const wide = await frame.locator('body').evaluate((b) => document.documentElement.scrollWidth - document.documentElement.clientWidth || b.scrollWidth - b.clientWidth)
  expect(wide).toBeLessThanOrEqual(0)
}

// fits checks that the frame has the height of its content: nothing is cut
// off and no blank space is left below.
export async function fits(page: Page, frame: FrameLocator) {
  await expect
    .poll(async () => {
      const content = await frame.locator('#root').evaluate((r) => r.getBoundingClientRect().height)
      const height = await page.locator('iframe').evaluate((f) => f.getBoundingClientRect().height)
      return Math.abs(height - content)
    })
    .toBeLessThanOrEqual(1)
}

// longLabels is a translation of every key of the string table that is much
// longer than its English text and starts with one long unbroken word. Every
// `{name}` place is kept, so values from the data are still shown.
export function longLabels(table: Record<string, string>): Record<string, string> {
  const word = 'Ünübersetzbarerlangerwortbestandteil'.repeat(2)
  return Object.fromEntries(Object.entries(table).map(([key, english]) => [key, `${word} ${english} ${english}`]))
}

// noCollisions checks, for the buttons, badges and number cells of the frame,
// that none is wider than the frame or clipped by its own box, and that no two
// siblings overlap. It names each problem it finds.
export async function noCollisions(frame: FrameLocator): Promise<string[]> {
  return frame.locator('body').evaluate(() => {
    const selector = 'button, [data-slot="badge"], [data-figure] dt, [data-figure] dd, .tabular-nums, [data-slot="elapsed"]'
    const shown = [...document.querySelectorAll<HTMLElement>(selector)].filter((e) => {
      const r = e.getBoundingClientRect()
      return r.width >= 2 && r.height >= 2 && getComputedStyle(e).visibility !== 'hidden'
    })
    const name = (e: Element) => `${e.tagName.toLowerCase()}${e.getAttribute('data-slot') ? `[${e.getAttribute('data-slot')}]` : ''} "${(e.textContent ?? '').trim().slice(0, 30)}"`
    const problems: string[] = []
    const width = document.documentElement.clientWidth
    for (const e of shown) {
      const r = e.getBoundingClientRect()
      if (r.left < -0.5 || r.right > width + 0.5) problems.push(`outside the frame: ${name(e)}`)
      if (e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).display !== 'inline') problems.push(`clipped: ${name(e)}`)
    }
    for (const a of shown) {
      for (const b of shown) {
        if (a === b || a.parentElement !== b.parentElement || a.compareDocumentPosition(b) !== Node.DOCUMENT_POSITION_FOLLOWING) continue
        const x = a.getBoundingClientRect()
        const y = b.getBoundingClientRect()
        const wide = Math.min(x.right, y.right) - Math.max(x.left, y.left)
        const high = Math.min(x.bottom, y.bottom) - Math.max(x.top, y.top)
        if (wide > 1 && high > 1) problems.push(`overlap: ${name(a)} and ${name(b)}`)
      }
    }
    return problems
  })
}
