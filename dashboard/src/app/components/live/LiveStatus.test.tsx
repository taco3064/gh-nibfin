import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { initialFeed, type LiveFeedState } from '@/app/lib/live-feed'
import { LiveStatus } from './LiveStatus'

const open: LiveFeedState = { ...initialFeed, connection: 'open' }
const checked: LiveFeedState = { ...open, checkedAt: '2026-11-25T08:00:00Z' }
const data = { repos: [], summary: {}, runners: {} } as unknown as LiveFeedState['data']
const render = (feed: LiveFeedState, updating?: boolean) => renderToStaticMarkup(<LiveStatus feed={feed} updating={updating} />)

describe('LiveStatus', () => {
  it('says that it is updating, with the old time kept hidden, also before any data', () => {
    const html = render(checked, true)
    expect(html).toContain('Updating: getting the current data…')
    expect(html).toContain('motion-safe:animate-spin')
    expect(html).toContain('<div hidden=""><p data-slot="freshness"')
  })

  it('shows the freshness when not updating', () => {
    const html = render(checked)
    expect(html).not.toContain('Updating')
    expect(html).toContain('<div><p data-slot="freshness"')
  })

  it('replaces the unconfirmed mark while updating', () => {
    const unchecked: LiveFeedState = { ...open, data }
    expect(render(unchecked)).toContain('Not confirmed by a GitHub check yet')
    expect(render(unchecked, true)).not.toContain('Not confirmed')
  })
})
