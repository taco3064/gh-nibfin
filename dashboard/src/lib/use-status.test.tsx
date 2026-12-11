import { describe, expect, it, vi } from 'vitest'

import { DataSourceContext } from '@/lib/data-source'
import { fakeSource, mount } from '@/lib/testing'
import { useStatus, type Status } from '@/lib/use-status'

// The proof is read when use-status loads, so the address bar must exist
// before the imports.
vi.hoisted(() => {
  vi.stubGlobal('location', { hash: '', pathname: '/', search: '' })
  vi.stubGlobal('history', { replaceState: () => {} })
})

describe('useStatus', () => {
  it('sends nothing without a proof, neither to the server nor to the data source', async () => {
    const fetched = vi.fn()
    vi.stubGlobal('fetch', fetched)
    let status: Status | undefined
    function Probe() {
      status = useStatus()
      return null
    }
    const mounted = await mount(
      <DataSourceContext value={fakeSource()}>
        <Probe />
      </DataSourceContext>,
    )
    expect(status).toMatchObject({ connection: { state: 'no-proof' }, live: { state: 'connecting' }, reading: false })
    expect(fetched).not.toHaveBeenCalled()
    await mounted.unmount()
  })
})
