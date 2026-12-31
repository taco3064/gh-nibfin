import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { Capacity } from './Capacity'

const runners = { online: 0, total: 0, slots: [], queued: 0, running: 0 }
const noPlace = 'A station is online, but it has no free place for these repositories right now, for example because it is busy with other work.'
const changes = 'The number of jobs can change, because the station also works on other repositories.'

describe('Capacity', () => {
  it('shows the stored capacity', () => {
    const html = renderToStaticMarkup(<Capacity runners={runners} />)
    expect(html).toContain('No station is online.')
    expect(html).not.toContain('invisible')
    expect(html).not.toContain('Waiting for the current data')
  })

  it('says an online station has no free place, not that none is online', () => {
    for (const data of [{ ...runners, online: 1, shared: { total: 0, busy: 0 } }, { ...runners, online: 1 }]) {
      const html = renderToStaticMarkup(<Capacity runners={data} />)
      expect(html).toContain(noPlace)
      expect(html).not.toContain('No station is online.')
      expect(html).toContain('0 jobs · 0 busy · 0 idle')
      expect(html).not.toContain('data-slot="runner-card"')
      expect(html.split(changes)).toHaveLength(2)
    }
  })

  it('says no station is online when none is', () => {
    const html = renderToStaticMarkup(<Capacity runners={{ ...runners, shared: { total: 0, busy: 0 } }} />)
    expect(html).toContain('No station is online.')
    expect(html).not.toContain(noPlace)
    expect(html.split(changes)).toHaveLength(2)
  })

  it('shows the cards and counts with a place, without an empty text', () => {
    const html = renderToStaticMarkup(<Capacity runners={{ ...runners, online: 1, shared: { total: 2, busy: 1 } }} />)
    expect(html).toContain('2 jobs · 1 busy · 1 idle')
    expect(html.match(/data-slot="runner-card"/g)).toHaveLength(2)
    expect(html).not.toContain('data-empty="runners"')
    expect(html.split(changes)).toHaveLength(2)
  })

  it('hides the no-free-place text while updating', () => {
    const html = renderToStaticMarkup(<Capacity runners={{ ...runners, online: 1 }} updating />)
    const hidden = html.indexOf('invisible" aria-hidden="true"')
    expect(hidden).toBeGreaterThan(-1)
    expect(html.indexOf(noPlace)).toBeGreaterThan(hidden)
    expect(html.indexOf(noPlace)).toBeLessThan(html.indexOf('Waiting for the current data…'))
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
