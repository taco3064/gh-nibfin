import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { LoadingContext } from '@/lib/loading-context'
import type { CurrentJob, RepoIssues, RunnerState, StatusIssue } from '@/lib/status'

import { RunnerTile, type TileProps } from './runner-tiles'

const url = 'https://github.com/acme/web/issues/42'
const now = Date.parse('2026-11-30T12:00:00Z')

const slot: RunnerState = { slot: 'claude-1', provider: 'claude', name: 'nibfin-claude-1', configured: true, unit: true, enabled: true, active: true, listed: true, status: 'online', busy: true }
const current: CurrentJob = { repo: 'acme/web', issue: 42, issueUrl: url, stage: 'deliver', startedAt: '2026-11-30T10:55:00Z', source: 'github' }
const issue: StatusIssue = {
  number: 42,
  title: 'Add CSV export to the reports page',
  url,
  labels: ['scope', 'shaped'],
  pause: false,
  pending: false,
  createdAt: '2026-11-01T00:00:00Z',
  runs: [],
}
const group: RepoIssues = { repo: 'acme/web', image: { ref: null, latest: null }, permission: 'WRITE', issues: [issue] }

function render(over: Partial<TileProps> = {}, loading: ReadonlySet<string> = new Set()): string {
  const props: TileProps = { slot, current, needsAdmin: false, activityRead: true, now, onChanged: () => {}, ...over }
  return renderToStaticMarkup(
    <LoadingContext.Provider value={loading}>
      <RunnerTile {...props} />
    </LoadingContext.Provider>,
  )
}

// from is html from the first occurrence of start to its end.
function from(html: string, start: string): string {
  const i = html.indexOf(start)
  expect(i).toBeGreaterThanOrEqual(0)
  return html.slice(i)
}

const count = (html: string, part: string) => html.split(part).length - 1
const link = `href="${url}"`

describe('RunnerTile', () => {
  it('draws a busy Runner with its listed Issue as the shared Issue element', () => {
    const html = render({ issue: { issue, group } })
    expect(html).toContain('data-state="busy"')
    const job = from(html, '<div data-slot="job"')
    const article = from(job, '<article')
    expect(article).toContain(`data-issue="${url}"`)
    const title = article.slice(article.indexOf('<h3'), article.indexOf('</h3>'))
    expect(title).toContain(link)
    expect(title).toContain('Add CSV export to the reports page')
    expect(article).toContain('data-action="pause"')
    // The tile keeps the Job's stage and time, ahead of the element.
    const own = job.slice(0, job.indexOf('<article'))
    expect(own).toMatch(/data-slot="stage"[^>]*>deliver</)
    expect(own).toContain('data-slot="elapsed"')
    expect(own).toContain('1h 05m')
    // The element owns the Issue link; the bare reference is gone.
    expect(count(job, link)).toBe(1)
    expect(job).not.toContain('data-slot="issue-unlisted"')
  })

  it('keeps the bare reference and says why without a listed Issue', () => {
    const job = from(render(), '<div data-slot="job"')
    expect(job).not.toContain('<article')
    expect(job).toMatch(new RegExp(`<a ${link}[^>]*>acme/web#42<`))
    expect(job).toMatch(/data-slot="stage"[^>]*>deliver</)
    expect(job).toContain('1h 05m')
    expect(job).toContain('data-slot="issue-unlisted"')
  })

  it('shows a loading line while the person view still reads its Issues', () => {
    const job = from(render({}, new Set(['repos'])), '<div data-slot="job"')
    expect(job).not.toContain('<article')
    expect(job).toContain('data-loading="repos"')
    expect(job).not.toContain('data-slot="issue-unlisted"')
  })

  it('leaves an idle tile without a Job block', () => {
    const html = render({ slot: { ...slot, busy: false }, current: undefined, issue: { issue, group } })
    expect(html).toContain('data-state="idle"')
    expect(html).not.toContain('data-slot="job"')
    expect(html).not.toContain('<article')
  })
})
