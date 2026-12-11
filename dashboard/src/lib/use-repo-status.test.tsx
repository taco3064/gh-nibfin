import { act } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { DataSourceContext, type DataSource } from '@/lib/data-source'
import { fakeSource, mount } from '@/lib/testing'
import { useRepoStatus, type RepoStatus } from '@/lib/use-repo-status'

describe('useRepoStatus', () => {
  it('reads the chosen repository from the data source, again on refresh', async () => {
    const value = { repo: 'github.com/o/r', issues: [] }
    const readStatus = vi.fn(async () => ({ ok: true as const, value }))
    let status: RepoStatus | undefined
    function Probe() {
      status = useRepoStatus()
      return null
    }
    const mounted = await mount(
      <DataSourceContext value={fakeSource({ readStatus: readStatus as DataSource['readStatus'] })}>
        <Probe />
      </DataSourceContext>,
    )
    expect(readStatus).not.toHaveBeenCalled()
    await act(async () => status!.open('github.com/o/r'))
    await act(async () => status!.refresh())
    expect(readStatus).toHaveBeenCalledTimes(2)
    expect(readStatus).toHaveBeenCalledWith('github.com/o/r', expect.any(Function), expect.any(AbortSignal))
    expect(status!.data).toEqual(value)
    await mounted.unmount()
  })
})
