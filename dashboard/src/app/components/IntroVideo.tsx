import { Play } from 'lucide-react'
import { useRef, useState } from 'react'
import { flushSync } from 'react-dom'

import { introPosterUrl, introVideoLength, introVideoTitle, introVideoUrl } from '@/app/lib/intro-video'

const frame = 'not-content block aspect-video w-full overflow-hidden rounded-xl border border-border bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring'

/**
 * The intro film on the Home page. Until the click it is a button showing the
 * poster, and the page holds no video element, so no part of the film is
 * requested.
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

  if (playing) {
    return <video ref={video} className={frame} data-slot="intro-video" aria-label={introVideoTitle} src={introVideoUrl} poster={introPosterUrl} controls playsInline />
  }

  return (
    <button type="button" className={`${frame} relative cursor-pointer p-0`} data-slot="intro-video" onClick={start}>
      <img className="absolute inset-0 size-full object-cover" src={introPosterUrl} alt="" width={1920} height={1080} loading="lazy" />
      <span className="absolute bottom-3 left-3 flex items-center gap-2 rounded-full border border-border bg-background px-3 py-1.5 text-sm font-semibold text-foreground">
        <Play aria-hidden="true" className="size-4 fill-current" />
        <span>Watch the intro</span>
        {' '}
        <span className="font-normal text-muted-foreground">{introVideoLength}</span>
      </span>
    </button>
  )
}
