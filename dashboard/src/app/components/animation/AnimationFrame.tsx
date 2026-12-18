import type { ReactNode, Ref } from 'react'
import { Pause, Play } from 'lucide-react'

import { Button } from '@/components/ui/button'

import type { AnimationState } from './use-animation-steps'

interface AnimationFrameProps {
  ref: Ref<HTMLElement>
  name: string
  caption: string
  // The scene in words. It must not change with the step, so a screen reader
  // gets one stable description.
  description: readonly string[]
  state: AnimationState
  step: number
  onToggle: () => void
  // The drawing, hidden from screen readers.
  children: ReactNode
}

/**
 * The frame of a website animation: its caption, the pause button, the drawing
 * and the same content as text.
 */
export function AnimationFrame({ ref, name, caption, description, state, step, onToggle, children }: AnimationFrameProps) {
  const paused = state === 'paused'
  return (
    <figure ref={ref} className="not-content @container m-0 flex flex-col gap-2" data-slot="animation" data-animation={name} data-state={state} data-step={step}>
      <div className="flex items-center justify-between gap-3">
        <figcaption className="min-w-0 text-sm text-muted-foreground">{caption}</figcaption>
        {/* The space is kept while the button is away, so nothing below moves. */}
        <div className="flex h-8 w-20 shrink-0 justify-end">
          {state !== 'static' && (
            <Button type="button" variant="outline" size="sm" className="border-border text-foreground" onClick={onToggle}>
              {paused ? <Play aria-hidden="true" /> : <Pause aria-hidden="true" />}
              {paused ? 'Play' : 'Pause'}
            </Button>
          )}
        </div>
      </div>
      <div aria-hidden="true">{children}</div>
      <ul className="sr-only">
        {description.map((line) => (
          <li key={line}>{line}</li>
        ))}
      </ul>
    </figure>
  )
}
