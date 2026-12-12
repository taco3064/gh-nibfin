import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { buildGraph } from '@/lib/graph'
import type { StatusIssue } from '@/lib/status'

import { UnlinkedList } from './unlinked-list'

const issue = (number: number, result: string): StatusIssue => ({
  number,
  title: `Issue ${number}`,
  url: `https://github.com/o/r/issues/${number}`,
  labels: ['scope'],
  pause: false,
  pending: false,
  createdAt: '2026-11-01T00:00:00Z',
  blockedBy: [],
  jobs: [{ stage: 'deliver', state: 'done', result }],
})

describe('UnlinkedList', () => {
  it("says in a compact row that the newest job stopped as the Issue closed, and keeps a failure's words", () => {
    // More than ten Issues make the rows compact; a search opens their groups.
    const issues = Array.from({ length: 11 }, (_, i) => issue(i + 1, i === 0 ? 'ISSUE_CLOSED' : 'JOB_FAILED'))
    const graph = buildGraph({ repo: 'o/r', issues })
    const html = renderToStaticMarkup(
      <UnlinkedList keys={[...graph.nodes.keys()]} query="Issue" context={new Set()} blocks={new Map()} graph={graph} access={{ permission: 'WRITE' }} onChanged={() => {}} />,
    )
    expect(html.match(/Last run stopped: Issue closed<\/span>/g)).toHaveLength(1)
    expect(html.match(/Last run failed<\/span>/g)).toHaveLength(10)
    expect(html).toContain('data-run="skipped"')
    expect(html).not.toContain('Last run skipped')
  })
})
