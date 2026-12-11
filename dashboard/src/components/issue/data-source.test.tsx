import { act } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { DataSourceContext, type DataSource } from '@/lib/data-source'
import type { Repair } from '@/lib/status'
import { fakeSource, mount } from '@/lib/testing'

import { useChange, type ChangeState } from './use-change'
import { useRepairTarget, type RepairTarget } from './use-repair-target'

const choose: Repair = { state: 'choose', reason: 'r', options: [{ number: 1, title: 't', consequence: 'c', issueChange: '', recommended: true }] }

async function target(source: DataSource, repair: Repair, enabled: boolean) {
  let seen: RepairTarget | undefined
  function Probe() {
    seen = useRepairTarget(repair, enabled)
    return null
  }
  const m = await mount(
    <DataSourceContext value={source}>
      <Probe />
    </DataSourceContext>,
  )
  await m.unmount()
  return seen
}

describe('useRepairTarget', () => {
  it('reads the schema from the data source for an enabled choose record', async () => {
    const commands = vi.fn(async () => ({ ok: true as const, value: [] }))
    expect(await target(fakeSource({ commands }), choose, true)).toEqual({ ready: false, reason: 'The server offers no resume command.' })
    expect(commands).toHaveBeenCalledTimes(1)
  })

  it.each([
    ['an act record', { state: 'act', reason: 'r' } as Repair, true],
    ['a disabled Repair', choose, false],
  ])('reads nothing for %s', async (_, repair, enabled) => {
    const commands = vi.fn(async () => ({ ok: true as const, value: [] }))
    expect(await target(fakeSource({ commands }), repair, enabled)).toEqual({ ready: true })
    expect(commands).not.toHaveBeenCalled()
  })
})

describe('useChange', () => {
  it('pauses through the data source and reports the confirmed changes', async () => {
    const changes = [{ url: 'u', result: 'paused' as const }]
    const changeIssues = vi.fn(async () => ({ state: 'done' as const, changes }))
    const onChanged = vi.fn()
    let change: ChangeState | undefined
    function Probe() {
      change = useChange(onChanged)
      return null
    }
    const m = await mount(
      <DataSourceContext value={fakeSource({ changeIssues })}>
        <Probe />
      </DataSourceContext>,
    )
    await act(() => change!.run('pause', ['u']))
    expect(changeIssues).toHaveBeenCalledExactlyOnceWith('pause', ['u'])
    expect(onChanged).toHaveBeenCalledWith(changes)
    await m.unmount()
  })
})
