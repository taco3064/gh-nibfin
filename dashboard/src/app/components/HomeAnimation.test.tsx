import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { caption, description, sceneAt, stages, STATIC_STEP } from '@/app/lib/home-animation'

import { HomeAnimation } from './HomeAnimation'
import { homeAnimationText } from './HomeAnimation.text'

const html = renderToStaticMarkup(<HomeAnimation />)
const scene = sceneAt(STATIC_STEP)

describe('HomeAnimation', () => {
  it('renders the static frame on the server, with no button', () => {
    expect(html).toContain('data-slot="animation" data-animation="home" data-state="static" data-step="0"')
    expect(html).not.toContain('<button')
    expect(html).toContain(caption)
    for (const s of stages) expect(html).toContain(`>${s}</li>`)
    for (const i of scene.issues) expect(html).toContain(`data-issue="${i.number}"`)
    expect(html).toContain('Blocked by #')
    expect(html).toContain(`data-value="${scene.delivered}"`)
  })

  it('hides the drawing from screen readers and gives them the text', () => {
    expect(html).toContain('<div aria-hidden="true">')
    expect(html.match(/<ul class="sr-only">.*<\/ul>/)?.[0].match(/<li>/g)).toHaveLength(description.length)
  })

  it('has a text version with the same content', () => {
    const text = homeAnimationText()
    expect(text).toContain(caption)
    for (const s of stages) expect(text).toContain(s)
    expect(text).toContain('Blocked by')
  })
})
