import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { LoadingContext } from '@/lib/loading-context'
import { ReadOnlyContext } from '@/lib/repo-source'
import type { StatusIssue } from '@/lib/status'

import { DependencyGraph } from './dependency-graph'

const issue = (number: number, blockedBy: number[]): StatusIssue => ({
  number,
  title: `Issue ${number}`,
  url: `https://github.com/acme/web/issues/${number}`,
  labels: ['scope'],
  pause: false,
  pending: false,
  createdAt: '2026-12-01T00:00:00Z',
  blockedBy: blockedBy.map((n) => ({ repo: 'acme/web', number: n, title: `Issue ${n}`, state: 'OPEN', url: `https://github.com/acme/web/issues/${n}` })),
})

describe('DependencyGraph', () => {
  it('says that pointing, focusing or tapping brings out an Issue’s arrows', () => {
    const html = renderToStaticMarkup(
      <ReadOnlyContext value={true}>
        <LoadingContext value={new Set<string>()}>
          <DependencyGraph data={{ repo: 'github.com/acme/web', issues: [issue(1, []), issue(2, [1])] }} onChanged={() => {}} />
        </LoadingContext>
      </ReadOnlyContext>,
    )
    expect(html).toContain('data-slot="graph-region"')
    expect(html).toContain('Point at, focus or tap an Issue to bring out its arrows')
    expect(html).toContain('arrows point from the Issue done first to the one done after it')
  })
})
