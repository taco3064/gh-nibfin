import { act, type ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import commandFile from '@/app/data/commands.json'
import { buildCardStrings } from '@/lib/card-strings'
import { cardText, CardTextContext } from '@/lib/card-text'
import { DataSourceContext } from '@/lib/data-source'
import { mount, type Mounted } from '@/lib/testing'

import { McpApp } from './App'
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
  title: 'Needs you',
  pause: false,
  pending: true,
  repair: {
    state: 'choose',
    reason: 'Pick one',
    record: `${url(1)}#issuecomment-2`,
    options: [
      { number: 1, title: 'Keep it', consequence: 'Nothing moves', issueChange: 'none', recommended: false },
      { number: 2, title: 'Change it', consequence: '', issueChange: '', recommended: true },
    ],
  },
})

const ok = (data: object): ToolResult => ({ structuredContent: data })

// worker is a fake Worker; answered Issues lose pending.
function worker() {
  const calls: { name: string; args: Record<string, unknown> }[] = []
  const state = { issues: [choose, issue(2), issue(3, { jobs: [{ stage: 'deliver', state: 'done', result: 'CI_FAILED' }] })] as object[] }
  const app = {
    async callServerTool({ name, arguments: args = {} }: { name: string; arguments?: Record<string, unknown> }) {
      calls.push({ name, args })
      if (name === 'view_repo') return ok({ repo: 'o/r', permission: 'WRITE', issues: state.issues })
      if (args.yes) {
        state.issues = state.issues.map((i) => (i === choose ? { ...choose, pending: false, repair: undefined } : i))
        return ok({ read_back: { decision: { confirmed: true }, labels: { confirmed: true, remaining: [] } } })
      }
      return ok({ ref: 'r1', changes: [{ item: 'decision', current: 'none', after: 'option' }] })
    },
  }
  return { app, calls }
}

// open mounts the card as main.tsx does: the translation of the labels the
// opening tool was given, in the context and in the source.
async function open(labels?: unknown, args: Record<string, unknown> = { repo: 'o/r' }) {
  const w = worker()
  const text = cardText(labels, buildCardStrings(commandFile as { path: string; short: string; long?: string }[]))
  const source = mcpSource(w.app, { opening: Promise.resolve({ tool: 'view_repo', args: { ...args, ...(labels === undefined ? {} : { labels }) } }), text })
  const m = await mount(
    <CardTextContext value={text}>
      <DataSourceContext value={source}>
        <McpApp read={source.readCard} />
      </DataSourceContext>
    </CardTextContext>,
  )
  return { m, ...w }
}

const click = (m: Mounted, match: (p: Record<string, unknown>) => boolean) =>
  act(async () => {
    const found = m.all((tag, p) => (tag === 'button' || tag === 'label') && match(p))[0]
    expect(found).toBeDefined()
    ;(found.onClick as (e: unknown) => void)({ preventDefault: () => {} })
  })
const press = (m: Mounted, label: string) => click(m, (p) => [p.children].flat().includes(label))

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  vi.stubGlobal('requestAnimationFrame', () => 0)
})
afterEach(() => {
  vi.unstubAllGlobals()
})

const labels = {
  'app.refresh': 'Aktualisieren',
  'badge.refreshOnly': 'Aktualisiert beim Klick',
  'status.needsCount': '{count} Issues brauchen Sie',
  'status.pausedCount': '{count} angehalten',
  'need.choose': 'Wartet auf Ihre Wahl',
  'stage.deliver': 'Lieferung',
  'op.submit': 'Absenden',
  'app.back': 'Zurück',
  'op.close': 'Schließen',
  'summary.confirmedOne': 'Bestätigt: der Eintrag wurde zurückgelesen.',
}

describe('the translation of the cards', () => {
  it('shows the translated fixed text and English for the rest', async () => {
    const { m } = await open(labels)
    const t = m.text()
    expect(t).toContain('Aktualisieren')
    expect(t).toContain('Aktualisiert beim Klick')
    expect(t).toContain('1 Issues brauchen Sie')
    expect(t).toContain('2 angehalten')
    expect(t).toContain('Wartet auf Ihre Wahl')
    // A string without a translation stays English.
    expect(t).toContain('Paused')
    expect(t).not.toContain('Refresh')
    await m.unmount()
  })

  it('never breaks on a bad labels', async () => {
    for (const bad of ['text', 7, null, [], ['app.refresh'], { 'app.refresh': '', 'badge.refreshOnly': 3, 'status.needsCount': 'Braucht Sie' }]) {
      const { m } = await open(bad)
      expect(m.text()).toContain('Refresh')
      expect(m.text()).toContain('Updates on Refresh')
      // A translation that leaves out the count shows the English text, so the count shows.
      expect(m.text()).toContain('Needs you (1)')
      expect(m.text()).toContain('Paused (2)')
      await m.unmount()
    }
  })

  it('keeps the translation through an Issue card, back and refresh, and never sends it', async () => {
    const { m, calls } = await open(labels)
    await click(m, (p) => p['data-open-issue'] === url(3))
    expect(m.text()).toContain('Lieferung')
    expect(m.text()).toContain('Zurück')
    expect(m.text()).not.toContain('Deliver')
    await click(m, (p) => p['data-action'] === 'refresh')
    expect(m.text()).toContain('Lieferung')
    expect(m.text()).toContain('Aktualisieren')
    await click(m, (p) => p['data-action'] === 'back')
    expect(m.text()).toContain('1 Issues brauchen Sie')
    expect(m.text()).toContain('Aktualisieren')
    // The first read and the Refresh call the opening tool with its arguments but `labels`.
    expect(calls).toEqual([
      { name: 'view_repo', args: { repo: 'o/r' } },
      { name: 'view_repo', args: { repo: 'o/r' } },
    ])
    await m.unmount()
  })

  it('keeps the translation through the answer to its read-back and sends no labels', async () => {
    const { m, calls } = await open(labels)
    await click(m, (p) => p['data-open-issue'] === url(1))
    await press(m, 'Absenden')
    expect(m.text()).toContain('Bestätigt: der Eintrag wurde zurückgelesen.')
    await press(m, 'Schließen')
    expect(calls.map((c) => c.name)).toEqual(['view_repo', 'exclusion', 'exclusion', 'view_repo'])
    expect(calls.every((c) => !('labels' in c.args))).toBe(true)
    await m.unmount()
  })

  it('does not translate data, even when a label key equals it', async () => {
    const data = { 'Needs you': 'Tr-title', 'Issue 2': 'Tr-issue', 'o/r': 'Tr-repo', 'Keep it': 'Tr-option', 'Pick one': 'Tr-reason', CI_FAILED: 'Tr-code' }
    const { m } = await open({ ...labels, ...data })
    expect(m.text()).toContain('Issue 2')
    expect(m.text()).toContain('Needs you')
    await click(m, (p) => p['data-open-issue'] === url(1))
    const t = m.text()
    expect(t).toContain('Pick one')
    expect(t).toContain('Keep it')
    expect(t).toContain('o/r')
    for (const v of Object.values(data)) expect(t).not.toContain(v)
    await m.unmount()
  })

  it('looks as it does today without labels', async () => {
    const plain = await open()
    const empty = await open({})
    expect(plain.m.text()).toBe(empty.m.text())
    expect(plain.m.text()).toContain('Updates on Refresh')
    await plain.m.unmount()
    await empty.m.unmount()
  })
})
