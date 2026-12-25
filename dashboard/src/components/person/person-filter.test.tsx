import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { DataSourceContext } from '@/lib/data-source'
import type { PersonView as PersonData, StatusIssue } from '@/lib/status'
import { fakeSource, mount, type Mounted } from '@/lib/testing'

import { PersonView } from './person-view'

// Radix's checkbox needs a real DOM: it renders a plain button.
vi.mock('@/components/ui/checkbox', () => ({
  Checkbox: (props: { checked?: boolean; onCheckedChange?: (on: boolean) => void; 'aria-label'?: string }) => <button type="button" data-checkbox {...props} />,
}))

const url = (n: number) => `https://github.com/acme/web/issues/${n}`
const issue = (n: number, over: Partial<StatusIssue> = {}): StatusIssue => ({
  number: n,
  title: `Issue ${n}`,
  url: url(n),
  labels: ['scope', 'shaped'],
  pause: false,
  pending: false,
  createdAt: '2026-11-01T00:00:00Z',
  jobs: [],
  blockedBy: [],
  ...over,
})

const view = (issues: StatusIssue[]): PersonData => ({
  nibfin: { path: 'worker', source: 'gist', host: 'absent' },
  host: { host: {}, memory: { totalKB: 1, availableKB: 1 }, providers: [] },
  latestImage: {},
  githubHost: 'github.com',
  user: 'octo',
  repos: [{ repo: 'acme/web', permission: 'WRITE', issues }],
  truncated: false,
  nibfinRepos: [],
})

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  vi.stubGlobal('requestAnimationFrame', () => 0)
})
afterEach(() => {
  vi.unstubAllGlobals()
})

const element = (data: PersonData) => (
  <DataSourceContext value={fakeSource({ localData: false })}>
    <PersonView data={data} onChanged={() => {}} />
  </DataSourceContext>
)

const toggle = (m: Mounted, name: 'waiting' | 'paused') => m.all((tag, p) => tag === 'button' && p['data-action'] === `show-${name}`)[0]
const press = (m: Mounted, name: 'waiting' | 'paused') =>
  act(async () => {
    ;(toggle(m, name).onClick as (e: unknown) => void)({ preventDefault: () => {}, defaultPrevented: false })
  })
const listed = (m: Mounted) => m.all((tag, p) => tag === 'article' && p['data-issue'] !== undefined).map((p) => p['data-issue'])

const mixed = [issue(1, { pending: true }), issue(2, { pause: true }), issue(3, { pause: true }), issue(4, { pause: true, pending: true }), issue(5)]

describe('the two filters of the Needs you tile', () => {
  it('counts the groups apart and shows one of them at a time under constant names', async () => {
    const m = await mount(element(view(mixed)))
    expect(m.text()).toContain('2waiting for you')
    expect(m.text()).toContain('2paused')
    expect(listed(m)).toHaveLength(5)
    const pressed = () => (['waiting', 'paused'] as const).map((n) => toggle(m, n)['aria-pressed'])
    expect(pressed()).toEqual([false, false])

    await press(m, 'waiting')
    expect(pressed()).toEqual([true, false])
    expect(listed(m)).toEqual([url(1), url(4)])
    expect(m.text()).toContain('Showing 2 Issues that wait for you')

    await press(m, 'paused')
    expect(pressed()).toEqual([false, true])
    expect(listed(m)).toEqual([url(2), url(3)])
    expect(m.text()).toContain('Showing 2 paused Issues')
    expect(m.text()).toContain('Show waiting')
    expect(m.text()).toContain('Show paused')
    // The numbers still count the whole read.
    expect(m.text()).toContain('2waiting for you')

    await press(m, 'paused')
    expect(pressed()).toEqual([false, false])
    expect(listed(m)).toHaveLength(5)
    await m.unmount()
  })

  it.each([
    ['nothing', [issue(5)], ['waiting', 'paused'], ['No Issue waits for you.', 'No Issue is paused.']],
    ['only waiting Issues', [issue(1, { pause: true, pending: true })], ['paused'], ['No other Issue is paused.']],
    ['only paused Issues', [issue(2, { pause: true })], ['waiting'], ['No Issue waits for you.']],
  ] as const)('disables the button of an empty group with %s', async (_, issues, disabled, reasons) => {
    const m = await mount(element(view([...issues])))
    for (const n of ['waiting', 'paused'] as const) expect(toggle(m, n).disabled).toBe((disabled as readonly string[]).includes(n))
    for (const reason of reasons) expect(m.text()).toContain(reason)
    await m.unmount()
  })

  it('drops the selected Issues that switching the filter hides', async () => {
    const m = await mount(element(view(mixed)))
    const box = (n: number) => m.all((_, p) => p['data-checkbox'] !== undefined && p['aria-label'] === `Select #${n}`)[0]
    await press(m, 'waiting')
    await act(async () => (box(1).onCheckedChange as (on: boolean) => void)(true))
    expect(box(1).checked).toBe(true)
    await press(m, 'paused')
    await press(m, 'paused')
    expect(box(1).checked).toBe(false)
    await m.unmount()
  })

  it('words one Issue in the singular', async () => {
    const m = await mount(element(view([issue(1, { pending: true }), issue(2, { pause: true })])))
    await press(m, 'waiting')
    expect(m.text()).toContain('Showing 1 Issue that waits for you')
    await press(m, 'paused')
    expect(m.text()).toContain('Showing 1 paused Issue')
    await m.unmount()
  })
})
