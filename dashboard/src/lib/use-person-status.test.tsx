import { act } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { DataSourceContext, type DataSource } from '@/lib/data-source'
import type { LiveEnd, LiveEvent } from '@/lib/live'
import { fakeSource, mount } from '@/lib/testing'
import { usePersonStatus, type PersonStatus } from '@/lib/use-person-status'
import type { PersonView } from '@/lib/status'

const view = (host: string) => ({ host: { host: { name: host } }, repos: [] }) as unknown as PersonView

async function render(source: DataSource, start = true) {
  const seen: PersonStatus[] = []
  function Probe() {
    seen.push(usePersonStatus(start))
    return null
  }
  const mounted = await mount(
    <DataSourceContext value={source}>
      <Probe />
    </DataSourceContext>,
  )
  return { mounted, last: () => seen[seen.length - 1] }
}

describe('usePersonStatus', () => {
  it('fills the data from the source’s stream and reads once when it ends before a snapshot', async () => {
    let emit: (e: LiveEvent) => void = () => {}
    let end: (e: LiveEnd) => void = () => {}
    const live = vi.fn((onEvent: (e: LiveEvent) => void) => {
      emit = onEvent
      return new Promise<LiveEnd>((resolve) => {
        end = resolve
      })
    })
    const readStatus = vi.fn(async () => ({ ok: true as const, value: view('read') }))
    const { mounted, last } = await render(fakeSource({ live, readStatus: readStatus as DataSource['readStatus'] }))

    expect(last()).toMatchObject({ live: { state: 'connecting' }, reading: true })
    await act(async () => emit({ event: 'partial', at: '', result: view('partial'), loading: ['host'] }))
    expect(last().loading.has('host')).toBe(true)
    expect(readStatus).not.toHaveBeenCalled()

    await act(async () => end({ reason: 'closed', error: { code: 'stream_closed', message: 'ended' } }))
    expect(readStatus).toHaveBeenCalledExactlyOnceWith('', expect.any(Function))
    expect(last().data).toEqual(view('read'))
    expect(last().live).toEqual({ state: 'off', error: { code: 'stream_closed', message: 'ended' } })

    // Refresh reconnects the ended stream.
    await act(async () => last().refresh())
    expect(live).toHaveBeenCalledTimes(2)
    await act(async () => emit({ event: 'snapshot', at: '2026-12-01T00:00:00Z', result: view('snapshot') }))
    expect(last()).toMatchObject({ data: view('snapshot'), live: { state: 'on' }, reading: false, readAt: Date.parse('2026-12-01T00:00:00Z') })
    await mounted.unmount()
  })

  it('reads once from a source without a stream, again on Refresh, with the stream fields unset', async () => {
    let n = 0
    const readStatus = vi.fn(async () => ({ ok: true as const, value: view(`read ${++n}`) }))
    const { mounted, last } = await render(fakeSource({ readStatus: readStatus as DataSource['readStatus'] }))

    expect(readStatus).toHaveBeenCalledTimes(1)
    expect(last()).toMatchObject({ data: view('read 1'), reading: false })
    await act(async () => last().refresh())
    await act(async () => last().onChanged([]))
    expect(readStatus).toHaveBeenCalledTimes(3)
    expect(last().data).toEqual(view('read 3'))
    for (const key of ['live', 'hostFeed', 'checkError', 'liveReadError'] as const) expect(last()[key]).toBeUndefined()
    await mounted.unmount()
  })

  it('reads nothing until started', async () => {
    const { mounted, last } = await render(fakeSource(), false)
    expect(last()).toMatchObject({ reading: false, data: undefined })
    await mounted.unmount()
  })
})
