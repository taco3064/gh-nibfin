import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it, vi } from 'vitest'

import type { IssueJob, StatusIssue } from '@/lib/status'
import { text } from '@/lib/testing'

// The dialog parts render their children inline, in place of the Portal that
// renders nothing on the server, so the run rows show in the markup.
vi.mock('@/components/ui/dialog', () => {
  const part = () => ({ children }: { children?: ReactNode }) => <div>{children}</div>
  return { Dialog: part(), DialogContent: part(), DialogDescription: part(), DialogHeader: part(), DialogTitle: part(), DialogTrigger: part() }
})

import { IssueRunsDialog } from './issue-runs-dialog'

const rows = (jobs: IssueJob[]) => {
  const issue: StatusIssue = { number: 7, title: 'Seven', url: '', labels: [], pause: false, pending: false, createdAt: '', jobs }
  return renderToStaticMarkup(<IssueRunsDialog issue={issue} repo="o/r" />)
}

const held: IssueJob = { stage: 'route', state: 'held', code: 'GITHUB_READ_FAILED', startedAt: '2026-12-01T10:00:00Z' }

describe('the run history', () => {
  it('shows why a job is held, as plain text', () => {
    const html = rows([{ ...held, reason: 'GitHub answered <b>502</b>; retry' }])
    expect(text(html)).toContain('Reason: GitHub answered <b>502</b>; retry')
    expect(html).not.toContain('<b>')
  })

  it('shows only the code of a held job without a reason', () => {
    const out = text(rows([held]))
    expect(out).toContain('held GITHUB_READ_FAILED')
    expect(out).not.toContain('Reason:')
  })
})
