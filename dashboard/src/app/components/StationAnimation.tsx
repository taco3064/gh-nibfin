import { useRef } from 'react'
import { Check, Clock, LoaderCircle } from 'lucide-react'

import { cn } from '@/lib/utils'
import { AnimationFrame } from '@/app/components/animation/AnimationFrame'
import { useAnimationSteps } from '@/app/components/animation/use-animation-steps'
import { caption, description, STATIC_STEP, stationSceneAt, type PlacedJob, type StationJob } from '@/app/lib/station-animation'

const STEP_MS = 1400

const states = {
  waiting: { label: 'Waiting', Icon: Clock, card: 'border-border-subtle', text: 'text-muted-foreground' },
  running: { label: 'Running', Icon: LoaderCircle, card: 'border-primary', text: 'text-foreground' },
  done: { label: 'Done', Icon: Check, card: 'border-success', text: 'text-success' },
}

// Where a Job sits: column 0 is the waiting line, column 1 the places.
type Seat = StationJob & { column: 0 | 1; row: number; state: keyof typeof states }

function Job({ seat }: { seat: Seat }) {
  const { label, Icon, card, text } = states[seat.state]
  return (
    // A quarter of the drawing's box in two columns and three rows, moved by
    // whole widths and heights of itself.
    <div
      className="absolute top-0 left-0 h-14 w-1/2 p-1 ease-out motion-safe:transition-transform motion-safe:duration-700"
      style={{ transform: `translate(${seat.column * 100}%, ${seat.row * 100}%)` }}
      data-slot="station-job"
      data-job={seat.number}
      data-state={seat.state}
      data-row={seat.row}
    >
      <div className={cn('flex h-full flex-col justify-center rounded-lg border bg-card px-2 text-xs leading-4 text-card-foreground', card)}>
        <span className="font-medium tabular-nums">#{seat.number} {seat.stage}</span>
        <span className={cn('flex items-center gap-1', text)}>
          <Icon aria-hidden="true" className="size-3 shrink-0" />
          {label}
        </span>
      </div>
    </div>
  )
}

/**
 * The Stations page's animation: waiting Jobs take the station's free places
 * up to its concurrent job count, and the next one takes a place when a Job
 * finishes.
 */
export function StationAnimation() {
  const figure = useRef<HTMLElement>(null)
  const { step, state, toggle } = useAnimationSteps(figure, STEP_MS, STATIC_STEP)
  const { waiting, places } = stationSceneAt(step)
  const seats: Seat[] = [
    ...places.flatMap((p: PlacedJob | null, row) => (p ? [{ ...p, column: 1 as const, row }] : [])),
    ...waiting.map((w, row) => ({ ...w, column: 0 as const, row, state: 'waiting' as const })),
    // Kept in number order, so a Job's element never moves in the DOM, which
    // would cut its transition short.
  ].sort((a, b) => a.number - b.number)
  return (
    <AnimationFrame ref={figure} name="station" caption={caption} description={description} state={state} step={step} onToggle={toggle}>
      <div className="rounded-lg border border-border-subtle p-1">
        <div className="grid grid-cols-2 text-xs font-semibold text-foreground">
          <span className="px-1">Waiting</span>
          <span className="px-1">Concurrent jobs</span>
        </div>
        <div className="relative h-42">
          {places.map((p, row) => (
            <div key={row} className="absolute left-1/2 h-14 w-1/2 p-1" style={{ top: `${row * 3.5}rem` }} data-slot="station-place" data-free={p === null}>
              {p === null && <div className="flex h-full items-center justify-center rounded-lg border border-dashed border-muted-foreground text-xs text-muted-foreground">Free</div>}
            </div>
          ))}
          {seats.map((seat) => (
            <Job key={seat.number} seat={seat} />
          ))}
        </div>
      </div>
    </AnimationFrame>
  )
}
