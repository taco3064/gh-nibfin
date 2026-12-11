import { act, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it, vi } from 'vitest'

import { DataSourceContext } from '@/lib/data-source'
import { fakeSource, mount } from '@/lib/testing'

import { JobLogDialog, LogError } from './job-log-dialog'

// The dialog parts render inline; the stand-in records how to open it.
const dialog = vi.hoisted(() => ({ open: (_: boolean) => {} }))
vi.mock('@/components/ui/dialog', () => {
  const part = ({ children }: { children?: ReactNode }) => <div>{children}</div>
  return {
    Dialog: ({ children, onOpenChange }: { children?: ReactNode; onOpenChange: (open: boolean) => void }) => {
      dialog.open = onOpenChange
      return <div>{children}</div>
    },
    DialogContent: part,
    DialogDescription: part,
    DialogHeader: part,
    DialogTitle: part,
    DialogTrigger: part,
  }
})

const id = '0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11'
const text = (html: string) => html.replaceAll('<!-- -->', '').replace(/<[^>]+>/g, '')

describe('LogError', () => {
  const error = { code: 'podman_failed', message: 'no container' }

  it('shows the original code and message', () => {
    const html = renderToStaticMarkup(<LogError id={id} error={error} elsewhere={false} />)
    expect(text(html)).toContain('The log could not be read: podman_failed: no container')
    expect(html).not.toContain('log-elsewhere')
  })

  it('says the log is on the host that ran the job, with the command, for an Issue run record', () => {
    for (const code of ['host_log_missing', 'podman_failed', 'not_found']) {
      const html = renderToStaticMarkup(<LogError id={id} error={{ code, message: 'm' }} elsewhere />)
      expect(text(html)).toContain(`${code}: m`)
      expect(text(html)).toContain('The log stays on the host that ran the job')
      expect(text(html)).toContain(`nibfin host log ${id}`)
    }
  })
})

describe('JobLogDialog', () => {
  it('reads the log from the data source once it opens, not again on a re-render', async () => {
    const jobLog = vi.fn(async () => ({ ok: true as const, value: 'the log text' }))
    const source = fakeSource({ jobLog })
    const m = await mount(
      <DataSourceContext value={source}>
        <JobLogDialog id={id} title="t" issue={{ repo: 'github.com/o/r', number: 7 }} />
      </DataSourceContext>,
    )
    expect(jobLog).not.toHaveBeenCalled()
    await act(async () => dialog.open(true))
    await act(async () => dialog.open(true))
    expect(jobLog).toHaveBeenCalledExactlyOnceWith(id, { repo: 'github.com/o/r', number: 7 })
    expect(m.text()).toContain('the log text')
    await m.unmount()
  })
})
