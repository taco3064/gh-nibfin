// The Home page's live row, rendered with the Worker stream replaced.

import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it, vi } from 'vitest'

import { useLiveFeed, type LiveFeedState } from '@/app/lib/live-feed'

import { LiveSummary } from './LiveSummary'
import { liveSummaryText } from './LiveSummary.text'

vi.mock('@/app/lib/live-feed', () => ({ useLiveFeed: vi.fn<() => unknown>() }))
// The stream's URL is a build setting, which only an Astro build provides.
vi.mock('@/app/lib/live-url', () => ({ liveUrl: 'wss://live.test/live' }))

function render(feed: Partial<LiveFeedState>) {
  vi.mocked(useLiveFeed).mockReturnValue({ connection: 'connecting', errors: [], ...feed } as LiveFeedState)
  return renderToStaticMarkup(<LiveSummary />)
}

describe('LiveSummary', () => {
  it('reads both counts as not read yet before data arrives', () => {
    const html = render({})
    expect(html.match(/Not read yet/g)).toHaveLength(2)
    expect(html).toContain('Connecting…')
    expect(html).toContain('live/')
    expect(html).not.toContain('data-note="summary-error"')
  })

  it('shows the two counts from their start date, without the trend', () => {
    const html = render({ connection: 'open', data: { repos: [], summary: { since: '2026-11-21', created: 128, delivered: 57, days: [] } } as never })
    expect(html).toContain('data-value="128"')
    expect(html).toContain('data-value="57"')
    expect(html).toContain('Issues since 21 Nov 2026')
    expect(html).not.toContain('delivered-trend')
  })

  it('says why the summary could not be read', () => {
    const html = render({ data: { repos: [], summary: { error: { code: 'github_api_failed', message: 'HTTP 502' } } } as never })
    expect(html.replaceAll('<!-- -->', '')).toContain('Summary could not be read: github_api_failed: HTTP 502')
  })

  it('describes the two counts and the status in the text version, without the trend', () => {
    const text = liveSummaryText({}, { pageUrl: 'https://site.test/' })
    expect(text).toContain('Delivered automatically')
    expect(text).toContain('See the live view')
    expect(text).not.toContain('per day')
  })
})
