import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import type { RepoSource } from '@/lib/repo-source'

import { RepoView, type GraphFrameProps } from './repo-view'

const status: RepoSource = {
  repo: 'github.com/o/r',
  data: { repo: 'github.com/o/r', issues: null, issuesError: { code: 'github_api_failed', message: 'HTTP 502' } },
  loading: new Set(),
  reading: false,
  open: () => {},
  refresh: () => {},
  onChanged: () => {},
}

describe('RepoView', () => {
  it('shows the dependency graph as it is without a frame', () => {
    expect(renderToStaticMarkup(<RepoView status={status} listReading={false} readOnly />)).toContain('Issues could not be read')
  })

  it('gives a graph frame the data it wraps', () => {
    const Frame = ({ data }: GraphFrameProps) => <p>{data.issuesError?.message}</p>
    const html = renderToStaticMarkup(<RepoView status={status} listReading={false} readOnly graphFrame={Frame} />)
    expect(html).toContain('<p>HTTP 502</p>')
    expect(html).not.toContain('data-slot="dependency-graph"')
  })
})
