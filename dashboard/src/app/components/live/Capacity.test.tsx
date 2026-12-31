import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { Capacity } from './Capacity'

const runners = { online: 0, total: 0, slots: [], queued: 0, running: 0 }

describe('Capacity', () => {
  it('shows the stored capacity', () => {
    const html = renderToStaticMarkup(<Capacity runners={runners} />)
    expect(html).toContain('No station is online.')
    expect(html).not.toContain('invisible')
    expect(html).not.toContain('Waiting for the current data')
  })

  it('hides the old capacity, keeping its room, while updating', () => {
    const html = renderToStaticMarkup(<Capacity runners={runners} updating />)
    expect(html).toContain('invisible" aria-hidden="true"')
    expect(html).toContain('Waiting for the current data…')
  })

  it('waits for live data without stored data', () => {
    expect(renderToStaticMarkup(<Capacity updating />)).toContain('Waiting for live data…')
  })
})
