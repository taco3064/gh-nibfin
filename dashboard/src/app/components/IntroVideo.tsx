import { Play } from 'lucide-react'
import { useRef, useState } from 'react'
import { flushSync } from 'react-dom'

import { introPosterUrl, introVideoCredit, introVideoCreditLabel, introVideoCreditUrl, introVideoLength, introVideoTitle, introVideoUrl } from '@/app/lib/intro-video'

const frame = 'not-content block aspect-video w-full overflow-hidden rounded-xl border border-border bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring'

/**
 * The intro film on the Home page, with one line under it on who built it.
 * Until the click the film is a button showing the poster, and the page holds
 * no video element, so no part of the film is requested. The label sits in
 * the poster's empty middle band so it never covers the burned-in caption
 * at the bottom centre.
 */
export function IntroVideo() {
  const [playing, setPlaying] = useState(false)
  const video = useRef<HTMLVideoElement>(null)

  const start = () => {
    // The player has to exist inside this click: a browser lets a film start
    // with sound only from the user's own gesture.
    flushSync(() => setPlaying(true))
    const player = video.current!
    // The focused button is gone, so keyboard focus moves to the player. A
    // poster only partly in view must not scroll the page to it.
    player.focus({ preventScroll: true })
    // A refused start leaves the player's own controls for another try.
    player.play().catch(() => {})
  }

  return (
    <div className="not-content" data-slot="intro-video-block">
      {playing
        ? <video ref={video} className={frame} data-slot="intro-video" aria-label={introVideoTitle} src={introVideoUrl} poster={introPosterUrl} controls playsInline />
        : (
            <button type="button" className={`${frame} relative cursor-pointer p-0`} data-slot="intro-video" onClick={start}>
              <img className="absolute inset-0 size-full object-cover" src={introPosterUrl} alt="" width={1920} height={1080} loading="lazy" />
              <span className="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 flex items-center gap-2 rounded-full border border-border bg-background px-3 py-1.5 text-sm font-semibold text-foreground">
                <Play aria-hidden="true" className="size-4 fill-current" />
                <span>Watch the intro</span>
                {' '}
                <span className="font-normal text-muted-foreground">{introVideoLength}</span>
              </span>
            </button>
          )}
      <p className="m-0 mt-2 text-xs text-muted-foreground">
        {introVideoCredit}
        {' '}
        <a href={introVideoCreditUrl} className="rounded-sm text-link underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring">{introVideoCreditLabel}</a>
      </p>
    </div>
  )
}
