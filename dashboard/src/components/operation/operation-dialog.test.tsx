import { act, type ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { DataSourceContext, type DataSource } from '@/lib/data-source'
import type { LoginState } from '@/lib/login'
import type { Command, Flag } from '@/lib/operation'
import { fakeSource, mount, type Mounted } from '@/lib/testing'

import { LoginPanel } from './login-panel'
import { InlineOperation, OperationDialog } from './operation-dialog'

// The dialog parts render their children inline, without a portal.
vi.mock('@/components/ui/dialog', () => {
  const part = ({ children }: { children?: ReactNode }) => <div>{children}</div>
  return { Dialog: part, DialogContent: part, DialogDescription: part, DialogFooter: part, DialogHeader: part, DialogTitle: part }
})

const flag: Flag = { name: 'label', shorthand: '', type: 'string', default: 'from the schema', usage: '', required: false, param: 'label' }
const command: Command = { path: 'nibfin thing', api: 'thing', short: 'Do a thing', long: '', args: null, flags: [flag] }
const ok = { ok: true as const }

const submit = (m: Mounted) =>
  act(async () => {
    const form = m.all((tag) => tag === 'form')[0]
    ;(form.onSubmit as (e: unknown) => void)({ preventDefault: () => {} })
  })

const press = (m: Mounted, label: string) =>
  act(async () => {
    const button = m.all((tag, p) => tag === 'button' && p.children !== undefined && [p.children].flat().includes(label))[0]
    ;(button.onClick as () => void)()
  })

async function open(over: Partial<DataSource>) {
  const source = fakeSource({
    plan: vi.fn(async () => ({ ok: true as const, value: { id: 'p1', plan: { steps: [] } } })) as DataSource['plan'],
    ...over,
  })
  const m = await mount(
    <DataSourceContext value={source}>
      <OperationDialog command={command} open onOpenChange={() => {}} />
    </DataSourceContext>,
  )
  return { m, source }
}

describe('OperationDialog', () => {
  it('builds its fields from the schema and plans and applies through the data source', async () => {
    const apply = vi.fn(async () => ({ ok: true as const, value: {} })) as unknown as DataSource['apply']
    const { m, source } = await open({ apply })
    expect(m.all((tag) => tag === 'input')[0].value).toBe('from the schema')

    await submit(m)
    expect(source.plan).toHaveBeenCalledExactlyOnceWith('thing', { label: 'from the schema' }, expect.any(Function), expect.any(AbortSignal))
    await press(m, 'Apply')
    expect(apply).toHaveBeenCalledExactlyOnceWith('p1', true, expect.any(Function), expect.any(AbortSignal))
    await m.unmount()
  })

  it('starts the preview when Enter is pressed in a field', async () => {
    const { m, source } = await open({ dropPlan: vi.fn(async () => {}) })
    const form = m.all((tag) => tag === 'form')[0]
    const preventDefault = vi.fn()
    await act(async () => {
      ;(form.onKeyDown as (e: unknown) => void)({
        key: 'Enter',
        defaultPrevented: false,
        nativeEvent: { isComposing: false },
        target: { tagName: 'INPUT', type: 'text' },
        preventDefault,
      })
    })
    expect(preventDefault).toHaveBeenCalled()
    expect(source.plan).toHaveBeenCalledTimes(1)
    await m.unmount()
  })

  it('drops a planned and unapplied plan through the data source on Cancel', async () => {
    const dropPlan = vi.fn(async () => {})
    const { m } = await open({ dropPlan })
    await submit(m)
    await press(m, 'Cancel')
    expect(dropPlan).toHaveBeenCalledExactlyOnceWith('p1')
    await m.unmount()
  })
})

describe('InlineOperation', () => {
  it('renders the same operation in the page, tells when it applies and leaves closing to its parent', async () => {
    const onApplying = vi.fn()
    const onClose = vi.fn()
    const onFinished = vi.fn()
    let answer: (v: unknown) => void = () => {}
    const source = fakeSource({
      plan: vi.fn(async () => ({ ok: true as const, value: { id: 'p1', plan: { steps: [] } } })) as DataSource['plan'],
      apply: vi.fn(() => new Promise((r) => (answer = r))) as unknown as DataSource['apply'],
    })
    const m = await mount(
      <DataSourceContext value={source}>
        <InlineOperation command={command} onClose={onClose} onApplying={onApplying} onFinished={onFinished} />
      </DataSourceContext>,
    )
    const inline = () => m.all((_, p) => p['data-slot'] === 'operation-inline')[0]
    expect(inline()['data-phase']).toBe('inputs')
    await submit(m)
    expect(inline()['data-phase']).toBe('preview')
    expect(onApplying).not.toHaveBeenCalled()
    await press(m, 'Apply')
    expect(onApplying.mock.calls).toEqual([[true]])
    // There is no dialog here, so the progress message names none.
    expect(m.text()).toContain('The result is shown here once it is read back.')
    expect(m.text()).not.toContain('dialog')
    await act(async () => answer({ ok: true, value: {} }))
    expect(onApplying.mock.calls).toEqual([[true], [false]])
    expect(inline()['data-phase']).toBe('finished')
    await press(m, 'Close')
    expect(onClose).toHaveBeenCalledOnce()
    await m.unmount()
    expect(onFinished).toHaveBeenCalledOnce()
  })
})

describe('LoginPanel', () => {
  it('sends the pasted code through the data source', async () => {
    const sendCode = vi.fn(async () => ok)
    const state: LoginState = { provider: 'claude', stage: 'authorizing', startedAt: 0, codeRequested: true, codeSent: false, exited: false }
    const onCodeSent = vi.fn()
    const m = await mount(
      <DataSourceContext value={fakeSource({ sendCode })}>
        <LoginPanel state={state} planId="p1" onCodeSent={onCodeSent} />
      </DataSourceContext>,
    )
    await act(async () => {
      const input = m.all((tag) => tag === 'input')[0]
      ;(input.onChange as (e: unknown) => void)({ target: { value: ' abc ' } })
    })
    await submit(m)
    expect(sendCode).toHaveBeenCalledExactlyOnceWith('p1', 'abc')
    expect(onCodeSent).toHaveBeenCalledWith('claude')
    await m.unmount()
  })
})
