import { act, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { DataSourceContext } from '@/lib/data-source'
import { fakeSource, mount, type Mounted } from '@/lib/testing'
import config from '@/../vite.config'

import { McpApp } from './App'
import { contractVersion } from './contract'
import { mcpSource, type ToolResult } from './mcp-source'

// Radix's radio group needs a real DOM: its parts render plain elements.
vi.mock('@/components/ui/radio-group', () => {
  const part = ({ children }: { children?: ReactNode }) => <div>{children}</div>
  return { RadioGroup: part, RadioGroupItem: part }
})

const url = (n: number) => `https://github.com/o/r/issues/${n}`
const issue = (n: number, over: object = {}) => ({
  number: n,
  title: `Issue ${n}`,
  url: url(n),
  labels: ['scope', 'shaped'],
  pause: true,
  pending: false,
  createdAt: '2026-11-01T00:00:00Z',
  jobs: [],
  blockedBy: [],
  ...over,
})
const choose = issue(1, {
  pause: false,
  pending: true,
  repair: {
    state: 'choose',
    reason: 'Pick one',
    record: `${url(1)}#issuecomment-2`,
    options: [
      { number: 1, title: 'Keep it', consequence: '', issueChange: '', recommended: false },
      { number: 2, title: 'Change it', consequence: '', issueChange: '', recommended: true },
    ],
  },
})

const ok = (data: object): ToolResult => ({ structuredContent: data })

// worker is a fake Worker; answered Issues lose pending.
function worker({ permission = 'WRITE', issues = [choose, ...[2, 3, 4, 5, 6, 7].map((n) => issue(n))] as object[] } = {}) {
  const calls: { name: string; args: Record<string, unknown> }[] = []
  const state = { issues, failRead: false }
  const app = {
    async callServerTool({ name, arguments: args = {} }: { name: string; arguments?: Record<string, unknown> }) {
      calls.push({ name, args })
      if (name === 'view_repo') {
        if (state.failRead) return { isError: true, structuredContent: { code: 'DOWN', message: 'no' } }
        return ok({ repo: 'o/r', permission, issues: state.issues })
      }
      if (args.yes) {
        state.issues = state.issues.map((i) => (i === choose ? { ...choose, pending: false, repair: undefined } : i))
        return ok({ read_back: { decision: { confirmed: true }, labels: { confirmed: true, remaining: [] } } })
      }
      return ok({ ref: 'r1', changes: [{ item: 'decision', current: 'none', after: 'option' }] })
    },
  }
  return { app, calls, state }
}

async function open(w = worker()) {
  const source = mcpSource(w.app, { opening: Promise.resolve({ tool: 'view_repo', args: { repo: 'o/r' } }) })
  const m = await mount(
    <DataSourceContext value={source}>
      <McpApp read={source.readCard} />
    </DataSourceContext>,
  )
  return { m, ...w }
}

const click = (m: Mounted, match: (p: Record<string, unknown>, tag: string) => boolean) =>
  act(async () => {
    const found = m.all((tag, p) => (tag === 'button' || tag === 'label') && match(p, tag))[0]
    expect(found).toBeDefined()
    ;(found.onClick as (e: unknown) => void)({ preventDefault: () => {} })
  })

const press = (m: Mounted, label: string) => click(m, (p) => [p.children].flat().includes(label))
const has = (m: Mounted, key: string, value: string) => m.all((_, p) => p[key] === value).length > 0

beforeEach(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  vi.stubGlobal('requestAnimationFrame', () => 0)
})
afterEach(() => {
  vi.unstubAllGlobals()
})

describe('McpApp', () => {
  it('says the view is refreshed by hand and has no tabs, theme control or viewport height', () => {
    const h = renderToStaticMarkup(
      <DataSourceContext value={fakeSource({ localData: false })}>
        <McpApp read={() => new Promise(() => {})} />
      </DataSourceContext>,
    )
    expect(h).toContain('Updates on Refresh')
    expect(h).toContain('data-action="refresh"')
    expect(h).not.toContain('Theme')
    expect(h).not.toContain('role="tab')
    expect(h).not.toMatch(/(min-)?h-(svh|dvh|screen)/)
  })

  it('lists five Issues that need you, counts the rest, and switches to an Issue card and back without a call', async () => {
    const { m, calls } = await open()
    expect(m.all((_, p) => p['data-open-issue'] !== undefined)).toHaveLength(5)
    expect(m.text()).toContain('2 more')
    await click(m, (p) => p['data-open-issue'] === url(2))
    expect(has(m, 'data-card', 'issue')).toBe(true)
    expect(has(m, 'data-card', 'status')).toBe(false)
    await click(m, (p) => p['data-action'] === 'back')
    expect(has(m, 'data-card', 'status')).toBe(true)
    expect(calls).toEqual([{ name: 'view_repo', args: { repo: 'o/r' } }])
    await m.unmount()
  })

  it('shows the delivered-trend card for view_delivered, with the period and time zone in the header', async () => {
    const calls: string[] = []
    const app = {
      async callServerTool({ name }: { name: string }) {
        calls.push(name)
        return ok({
          time_zone: 'Asia/Taipei',
          scope: { repo: 'o/r' },
          total: 2,
          repos: [{ repo: 'o/r', total: 2 }],
          days: [{ date: '2026-12-01', total: 2, repos: [{ repo: 'o/r', count: 2 }], complete: true }],
          complete: true,
        })
      },
    }
    const source = mcpSource(app, { opening: Promise.resolve({ tool: 'view_delivered', args: {} }) })
    const m = await mount(
      <DataSourceContext value={source}>
        <McpApp read={source.readCard} />
      </DataSourceContext>,
    )
    expect(has(m, 'data-card', 'delivered')).toBe(true)
    expect(has(m, 'data-card', 'status')).toBe(false)
    expect(has(m, 'data-slot', 'delivered-period')).toBe(true)
    expect(m.text()).toContain('Tue 1 Dec · Asia/Taipei')
    expect(m.text()).toContain('Updates on Refresh')
    expect(m.text()).toContain('Tue 1 Dec: 2 delivered (o/r 2)')
    await click(m, (p) => p['data-action'] === 'refresh')
    expect(calls).toEqual(['view_delivered', 'view_delivered'])
    await m.unmount()
  })

  it('keeps the header of the status card without a period', async () => {
    const { m } = await open()
    expect(has(m, 'data-card', 'status')).toBe(true)
    expect(has(m, 'data-slot', 'delivered-period')).toBe(false)
    await m.unmount()
  })

  it('words a newest Job stopped by its closed Issue as a neutral stop', async () => {
    const jobs = [{ stage: 'deliver', state: 'done', result: 'ISSUE_CLOSED', host: 'box' }]
    const { m } = await open(worker({ issues: [issue(2, { jobs })] }))
    await click(m, (p) => p['data-open-issue'] === url(2))
    expect(m.text()).toContain('Stopped: Issue closed on box')
    expect(m.text()).not.toContain('Failed: ')
    expect(m.all((_, p) => String(p.className).includes('text-danger'))).toHaveLength(0)
    await m.unmount()
  })

  it('draws no run bars or legend on the Issue card, and shows the newest finished job as text', async () => {
    const run = (result: string, endedAt: string) => ({ stage: 'deliver', state: 'done', result, endedAt })
    // An older Worker can still send several finished jobs.
    const several = [run('CI_FAILED', '2026-11-01T00:00:00Z'), run('success', '2026-11-02T00:00:00Z')]
    const { m } = await open(worker({ issues: [issue(2, { jobs: [several[1]] }), issue(3, { jobs: several })] }))
    for (const n of [2, 3]) {
      await click(m, (p) => p['data-open-issue'] === url(n))
      expect(m.all((_, p) => p['data-run'] !== undefined)).toHaveLength(0)
      expect(has(m, 'data-slot', 'run-legend')).toBe(false)
      expect(m.all((_, p) => p['data-slot'] === 'job')).toHaveLength(1)
      expect(m.text()).toContain('Succeeded')
      expect(m.text()).not.toContain('CI_FAILED')
      await click(m, (p) => p['data-action'] === 'back')
    }
    await m.unmount()
  })

  it('sends the recommended option at once, reads back and reads the opening tool again after Close', async () => {
    const { m, calls } = await open()
    await click(m, (p) => p['data-open-issue'] === url(1))
    await press(m, 'Submit')
    expect(calls.slice(1)).toEqual([
      { name: 'exclusion', args: { repo: 'o/r', issue: 1, option: 2 } },
      { name: 'exclusion', args: { repo: 'o/r', issue: 1, option: 2, ref: 'r1', yes: true } },
    ])
    expect(has(m, 'data-summary', 'confirmed')).toBe(true)
    await press(m, 'Close')
    expect(calls.at(-1)).toEqual({ name: 'view_repo', args: { repo: 'o/r' } })
    expect(has(m, 'data-slot', 'operation-inline')).toBe(false)
    await m.unmount()
  })

  it('does not offer an answered Issue again until it was read', async () => {
    const w = worker()
    const { m } = await open(w)
    await click(m, (p) => p['data-open-issue'] === url(1))
    await press(m, 'Submit')
    w.state.failRead = true
    await press(m, 'Close')
    expect(has(m, 'data-note', 'answered')).toBe(true)
    expect(has(m, 'data-note', 'read-error')).toBe(true)
    expect(has(m, 'data-slot', 'operation-inline')).toBe(false)
    w.state.failRead = false
    await click(m, (p) => p['data-action'] === 'refresh')
    expect(has(m, 'data-note', 'answered')).toBe(false)
    await m.unmount()
  })

  it('shows a choice without write permission as text only', async () => {
    const { m, calls } = await open(worker({ permission: 'TRIAGE' }))
    await click(m, (p) => p['data-open-issue'] === url(1))
    expect(has(m, 'data-slot', 'repair-read-only')).toBe(true)
    expect(has(m, 'data-slot', 'operation-inline')).toBe(false)
    expect(calls).toHaveLength(1)
    await m.unmount()
  })

  it('says when the open Issue is no longer listed', async () => {
    const w = worker()
    const { m } = await open(w)
    await click(m, (p) => p['data-open-issue'] === url(2))
    w.state.issues = []
    await click(m, (p) => p['data-action'] === 'refresh')
    expect(has(m, 'data-slot', 'not-listed')).toBe(true)
    await click(m, (p) => p['data-action'] === 'back')
    expect(has(m, 'data-slot', 'no-needs')).toBe(true)
    await m.unmount()
  })
})

describe('contract tag', () => {
  it('writes the contract version into the file head', async () => {
    const resolved = typeof config === 'function' ? await config({ mode: 'mcp-app', command: 'build' }) : await config
    const tag = (resolved.plugins ?? []).flat().find((p) => p && 'name' in p && p.name === 'nibfin-mcp-app-contract')
    const hook = tag && 'transformIndexHtml' in tag ? tag.transformIndexHtml : undefined
    const fn = typeof hook === 'function' ? hook : hook && 'handler' in hook ? hook.handler : undefined
    const tags = await (fn as unknown as () => Promise<{ tag: string; attrs: Record<string, string> }[]>)()
    expect(tags).toEqual([{ tag: 'meta', attrs: { name: 'nibfin-mcp-app-contract', content: String(contractVersion) }, injectTo: 'head' }])
    expect(Number.isInteger(contractVersion) && contractVersion > 0).toBe(true)
  })
})
