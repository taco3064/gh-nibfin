import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { cardText, CardTextContext } from '@/lib/card-text'
import { DataSourceContext } from '@/lib/data-source'
import { mount, type Mounted } from '@/lib/testing'

import { McpApp } from './App'
import { cardData } from './cards'
import { manualOf, type ManualIssue } from './manual'
import { mcpSource } from './mcp-source'

const url = (n: number) => `https://github.com/o/r/issues/${n}`
const manual = (n: number, over: Partial<ManualIssue> = {}): ManualIssue => ({
  repo: 'o/r',
  number: n,
  title: `Manual ${n}`,
  url: url(n),
  openBlockers: 0,
  blocking: 1,
  ready: true,
  ...over,
})
const paused = { number: 9, title: 'Issue 9', url: url(9), labels: ['scope'], pause: true, pending: false, jobs: [], blockedBy: [] }

const answer = (over: object = {}, issues: object[] = []) => ({
  user: 'me',
  repos: [{ repo: 'o/r', permission: 'WRITE', issues }],
  truncated: false,
  ...over,
})

describe('manualOf', () => {
  it('has no list and no note when the Worker does not send the field', () => {
    expect(manualOf({})).toEqual({ notes: [] })
  })

  it('keeps the order it was given', () => {
    const issues = [manual(2), manual(1, { ready: false, openBlockers: 2 })]
    expect(manualOf({ manualIssues: issues })).toEqual({ manual: { issues, complete: true }, notes: [] })
  })

  it('names a list that was not read, with its reason', () => {
    const error = { code: 'DOWN', message: 'no answer' }
    expect(manualOf({ manualIssues: null, manualIssuesError: error })).toEqual({
      manual: { issues: [], complete: false },
      notes: ['Your manual Issues were not read: DOWN: no answer'],
    })
    expect(manualOf({ manualIssues: null }).notes).toEqual(['Your manual Issues were not read: unknown'])
  })

  it('says that more may exist, also with an empty list', () => {
    expect(manualOf({ manualIssues: [], manualIssuesTruncated: true })).toEqual({
      manual: { issues: [], complete: false },
      notes: ['More manual Issues may exist than were read.'],
    })
  })

  it('leaves the automatic Issues and their completeness alone', () => {
    const data = cardData('view_person', answer({ manualIssues: null }, [paused]), {})
    expect(data.issues).toHaveLength(1)
    expect(data.paused).toHaveLength(1)
    expect(data.complete).toBe(true)
  })

  it('is not read for a repository card', () => {
    const data = cardData('view_repo', { repo: 'o/r', issues: [], manualIssues: [manual(1)] }, {})
    expect(data.manual).toBeUndefined()
    expect(data.notes).toEqual([])
  })
})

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

async function open(result: object, labels?: unknown, openLink?: (u: string) => void) {
  const calls: string[] = []
  const app = {
    async callServerTool({ name }: { name: string }) {
      calls.push(name)
      return { structuredContent: result as Record<string, unknown> }
    },
  }
  const words = cardText(labels)
  const source = mcpSource(app, { opening: Promise.resolve({ tool: 'view_person', args: {} }), text: words })
  const m = await mount(
    <CardTextContext value={words}>
      <DataSourceContext value={source}>
        <McpApp read={source.readCard} openLink={openLink} />
      </DataSourceContext>
    </CardTextContext>,
  )
  return { m, calls }
}

const rows = (m: Mounted) => m.all((tag, p) => tag === 'a' && p['data-manual-issue'] !== undefined)
const has = (m: Mounted, slot: string) => m.all((_, p) => p['data-slot'] === slot).length > 0

describe('the manual Issues of the status card', () => {
  it('lists ready and waiting Issues in order, with their state and the number waiting for each', async () => {
    const { m } = await open(
      answer({
        manualIssues: [
          manual(3, { blocking: 2 }),
          manual(1, { ready: false, openBlockers: 4, blocking: 0 }),
          manual(2, { ready: false, pause: true }),
          manual(4, { ready: false, pending: true, openBlockers: 1 }),
          manual(5, { ready: false }),
        ],
      }),
    )
    expect(rows(m).map((p) => p.href)).toEqual([url(3), url(1), url(2), url(4), url(5)])
    const text = m.text()
    expect(text).toContain('Only you can do (5)')
    expect(text).toContain('Can be done now')
    expect(text).toContain('Waiting. Open blockers: 4')
    expect(text).toContain('Paused')
    expect(text).toContain('Waiting. Open blockers: 1')
    expect(text).toContain('Pending')
    expect(text).toContain('Waiting. Open blockers: 0')
    expect(text).toContain('Open Issues waiting for it: 2')
    expect(text).toContain('Open Issues waiting for it: 0')
    expect(text).not.toContain('No Issue needs you.')
    expect(has(m, 'manual-more')).toBe(false)
    await m.unmount()
  })

  it('lists five and counts the rest', async () => {
    const { m } = await open(answer({ manualIssues: [1, 2, 3, 4, 5, 6, 7].map((n) => manual(n)) }, [paused]))
    expect(rows(m)).toHaveLength(5)
    expect(m.text()).toContain('Only you can do (7)')
    expect(m.text()).toContain('2 more. Ask in the conversation to see them.')
    expect(m.all((_, p) => p['data-open-issue'] !== undefined)).toHaveLength(1)
    await m.unmount()
  })

  it.each([
    ['there are none', { manualIssues: [] }],
    ['the Worker does not send the field', {}],
  ])('has no section when %s', async (_, over) => {
    const { m } = await open(answer(over))
    expect(has(m, 'manual')).toBe(false)
    expect(has(m, 'not-read')).toBe(false)
    expect(m.text()).toContain('No Issue needs you.')
    await m.unmount()
  })

  it.each([
    ['not read', { manualIssues: null, manualIssuesError: { code: 'DOWN', message: 'no' } }, 'Your manual Issues were not read: DOWN: no'],
    ['cut', { manualIssues: [], manualIssuesTruncated: true }, 'More manual Issues may exist than were read.'],
  ])('says so when they were %s, and does not claim that nothing needs you', async (_, over, note) => {
    const { m } = await open(answer(over))
    expect(has(m, 'manual')).toBe(false)
    expect(m.text()).toContain(note)
    expect(m.text()).toContain('No Issue that was read needs you.')
    expect(m.text()).not.toContain('No Issue needs you.')
    await m.unmount()
  })

  it('says that more exist above the listed ones', async () => {
    const { m } = await open(answer({ manualIssues: [manual(1)], manualIssuesTruncated: true }))
    expect(rows(m)).toHaveLength(1)
    expect(m.text()).toContain('More manual Issues may exist than were read.')
    await m.unmount()
  })

  it('opens the GitHub page through the host and keeps the status card', async () => {
    const openLink = vi.fn()
    const { m, calls } = await open(answer({ manualIssues: [manual(1)] }), undefined, openLink)
    // The shell catches the click of the anchor as it bubbles. The unit DOM
    // dispatches no events, so the handler gets an element shaped like it.
    const href = rows(m)[0].href as string
    class Anchor {
      closest() {
        return { getAttribute: () => href }
      }
    }
    vi.stubGlobal('Element', Anchor)
    const preventDefault = vi.fn()
    const shell = m.all((tag, p) => tag === 'div' && typeof p.onClick === 'function')[0]
    await act(async () => (shell.onClick as (e: unknown) => void)({ target: new Anchor(), preventDefault }))
    expect(openLink).toHaveBeenCalledWith(url(1))
    expect(preventDefault).toHaveBeenCalled()
    expect(m.all((_, p) => p['data-card'] === 'status')).toHaveLength(1)
    expect(m.all((_, p) => p['data-card'] === 'issue')).toHaveLength(0)
    expect(calls).toEqual(['view_person'])
    await m.unmount()
  })

  it('shows a row without a safe address as text', async () => {
    const { m } = await open(answer({ manualIssues: [manual(1, { url: 'javascript:alert(1)' })] }))
    expect(rows(m)).toHaveLength(0)
    expect(m.text()).toContain('Manual 1')
    await m.unmount()
  })

  it('shows a translated text and keeps titles as written', async () => {
    const { m } = await open(answer({ manualIssues: [manual(1)] }), { 'manual.ready': 'Jetzt möglich' })
    expect(m.text()).toContain('Jetzt möglich')
    expect(m.text()).toContain('Manual 1')
    expect(m.text()).toContain('Only you can do (1)')
    await m.unmount()
  })
})
