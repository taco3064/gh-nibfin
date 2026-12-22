import { act } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { introCoverUrl, introEmbedUrl, introVideoLength, introVideoTitle, introVideoUrl } from '@/app/lib/intro-video'
import { fakeMedia, mount, type Mounted } from '@/lib/testing'

import { IntroVideo } from './IntroVideo'
import { introVideoText } from './IntroVideo.text'

const frames = (view: Mounted) => view.all((tag) => tag === 'iframe')
const buttons = (view: Mounted) => view.all((tag) => tag === 'button')
const links = (view: Mounted) => view.all((tag) => tag === 'a')

const creditUrl = 'https://github.com/taco3064/nfex-intro'

async function click(view: Mounted) {
  const onClick = buttons(view)[0]!.onClick as () => void
  await act(async () => onClick())
}

describe('IntroVideo', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('shows the cover, label and length before the click, and no player', () => {
    const html = renderToStaticMarkup(<IntroVideo />)
    expect(html).toContain(`src="${introCoverUrl}"`)
    expect(html).toContain('Watch the intro')
    expect(html).toContain(introVideoLength)
    expect(html).not.toContain('<iframe')
    expect(html).not.toContain('youtube-nocookie')
    expect(html).not.toContain('youtu.be')
  })

  it('says under the video that Nibfin built it, before and after the click', async () => {
    const html = renderToStaticMarkup(<IntroVideo />)
    expect(html).toMatch(/<\/button><p [^>]*>This video was built by Nibfin, Issue by Issue\. <a [^>]*>nfex-intro<\/a><\/p>/)
    const view = await mount(<IntroVideo />)
    expect(links(view)).toEqual([expect.objectContaining({ href: creditUrl })])
    await click(view)
    expect(links(view)).toEqual([expect.objectContaining({ href: creditUrl })])
    await view.unmount()
  })

  it('replaces the button with the autoplaying player on click', async () => {
    const focus = vi.spyOn(fakeMedia, 'focus')
    const view = await mount(<IntroVideo />)
    expect(frames(view)).toHaveLength(0)
    await click(view)
    expect(frames(view)).toEqual([expect.objectContaining({ src: introEmbedUrl, title: introVideoTitle, allowFullScreen: true })])
    expect(introEmbedUrl).toContain('autoplay=1')
    expect(introEmbedUrl.startsWith('https://www.youtube-nocookie.com/embed/')).toBe(true)
    expect(String(frames(view)[0]!.allow)).toContain('autoplay')
    expect(focus).toHaveBeenCalledExactlyOnceWith({ preventScroll: true })
    expect(buttons(view)).toHaveLength(0)
    await view.unmount()
  })

  it('has a text version with the title, length, URL and who built it', () => {
    expect(introVideoText()).toBe(`[${introVideoTitle}](${introVideoUrl}) (${introVideoLength})\n\nThis video was built by Nibfin, Issue by Issue. [nfex-intro](${creditUrl})`)
  })
})
