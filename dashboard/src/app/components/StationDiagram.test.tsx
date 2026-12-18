import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { stationDiagram } from '@/app/lib/station-diagram'
import { StationDiagram } from './StationDiagram'

describe('StationDiagram', () => {
  const html = renderToStaticMarkup(<StationDiagram />)

  it('renders statically with its caption and a hidden reading list', () => {
    expect(html).toMatch(/^<figure/)
    expect(html).toContain('A station')
    const list = html.match(/<ol class="sr-only">(.*)<\/ol>/)![1]
    expect([...list.matchAll(/<li>/g)]).toHaveLength(stationDiagram.nodes.length)
  })

  it('renders the static frame of the animation after the diagram', () => {
    expect(html).toContain('data-animation="station" data-state="static" data-step="0"')
    expect(html.indexOf('data-animation="station"')).toBeGreaterThan(html.indexOf('</ol>'))
  })

  it('labels every edge', () => {
    for (const e of stationDiagram.edges) expect(e.label, `${e.from} -> ${e.to}`).toBeTruthy()
  })
})
