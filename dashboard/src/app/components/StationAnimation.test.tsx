import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { caption, description, STATIC_STEP, stationSceneAt } from '@/app/lib/station-animation'

import { StationAnimation } from './StationAnimation'

const html = renderToStaticMarkup(<StationAnimation />)
const scene = stationSceneAt(STATIC_STEP)
// What a reader sees or hears, without the markup.
const words = html.replace(/<[^>]*>/g, ' ')

describe('StationAnimation', () => {
  it('renders the static frame on the server, with no button', () => {
    expect(html).toContain('data-slot="animation" data-animation="station" data-state="static" data-step="0"')
    expect(html).not.toContain('<button')
    expect(html).toContain(caption)
    for (const j of [...scene.waiting, ...scene.places.filter((p) => p !== null)]) expect(html).toContain(`data-job="${j.number}"`)
    for (const text of ['Waiting', 'Concurrent jobs', 'Running', 'Done', 'Free']) expect(words).toContain(text)
  })

  it('hides the drawing from screen readers and gives them the text', () => {
    expect(html).toContain('<div aria-hidden="true">')
    expect(html.match(/<ul class="sr-only">.*<\/ul>/)?.[0].match(/<li>/g)).toHaveLength(description.length)
    expect(words).not.toMatch(/slot|pool|runner/i)
  })
})
