import { act } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { introPosterUrl, introVideoLength, introVideoPage, introVideoTitle, introVideoUrl } from '@/app/lib/intro-video'
import { fakeMedia, mount, type Mounted } from '@/lib/testing'

import { IntroVideo } from './IntroVideo'
import { introVideoText } from './IntroVideo.text'

const videos = (view: Mounted) => view.all((tag) => tag === 'video')
const buttons = (view: Mounted) => view.all((tag) => tag === 'button')

async function click(view: Mounted) {
  const onClick = buttons(view)[0]!.onClick as () => void
  await act(async () => onClick())
}

describe('IntroVideo', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('shows the poster, label and length before the click, and nothing of the film', () => {
    const html = renderToStaticMarkup(<IntroVideo />)
    expect(html).toContain(`src="${introPosterUrl}"`)
    expect(html).toContain('Watch the intro')
    expect(html).toContain(introVideoLength)
    expect(html).not.toContain('<video')
    expect(html).not.toContain(introVideoUrl)
  })

  it('replaces the button with a playing video on click', async () => {
    const play = vi.spyOn(fakeMedia, 'play')
    const focus = vi.spyOn(fakeMedia, 'focus')
    const view = await mount(<IntroVideo />)
    expect(videos(view)).toHaveLength(0)
    await click(view)
    expect(videos(view)).toEqual([expect.objectContaining({ src: introVideoUrl, poster: introPosterUrl, controls: true, playsInline: true, 'aria-label': introVideoTitle })])
    expect(videos(view)[0]).not.toHaveProperty('autoPlay')
    expect(play).toHaveBeenCalledTimes(1)
    expect(focus).toHaveBeenCalledExactlyOnceWith({ preventScroll: true })
    expect(buttons(view)).toHaveLength(0)
    await view.unmount()
  })

  it('keeps the player when the browser refuses to start it', async () => {
    // An unhandled rejection would fail the test run.
    vi.spyOn(fakeMedia, 'play').mockRejectedValue(new Error('NotAllowedError'))
    const view = await mount(<IntroVideo />)
    await click(view)
    expect(videos(view)).toHaveLength(1)
    await view.unmount()
  })

  it('has a text version with the title, length and URL', () => {
    expect(introVideoText()).toBe(`[${introVideoTitle}](${introVideoPage}) (${introVideoLength})`)
  })
})
