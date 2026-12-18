import { useRef } from 'react'
import { Circle, CircleCheckBig, CirclePlay, CircleStop, SkipForward, type LucideIcon } from 'lucide-react'

import { cn } from '@/lib/utils'
import { AnimationFrame } from '@/app/components/animation/AnimationFrame'
import { useAnimationSteps } from '@/app/components/animation/use-animation-steps'
import {
  caption,
  description,
  sceneAt,
  stageNames,
  statusName,
  STATIC_STEP,
  type SceneRound,
  type StageName,
  type StageState,
} from '@/app/lib/verification-animation'

const STEP_MS = 1600

// An interruption is not a failure, so it takes neither the warning nor the
// danger color.
const states: Record<StageState, { word: string; icon: LucideIcon; box: string; text: string }> = {
  idle: { word: 'Not started', icon: Circle, box: 'border-dashed border-border-subtle', text: 'text-muted-foreground' },
  running: { word: 'Running', icon: CirclePlay, box: 'border-primary bg-muted', text: 'text-foreground' },
  passed: { word: 'Passed', icon: CircleCheckBig, box: 'border-success bg-success-bg', text: 'text-success' },
  interrupted: { word: 'Interrupted', icon: CircleStop, box: 'border-info bg-info-bg', text: 'text-info' },
  skipped: { word: 'Skipped', icon: SkipForward, box: 'border-dashed border-border', text: 'text-muted-foreground' },
}

function Stage({ name, state }: { name: StageName; state: StageState }) {
  const { word, icon: Icon, box, text } = states[state]
  return (
    <li
      className={cn('m-0 flex min-w-0 flex-col items-center gap-0.5 rounded-md border px-1 py-1 motion-safe:transition-colors motion-safe:duration-500', box)}
      data-stage={name}
      data-status={state}
    >
      <span className="font-semibold text-foreground">{name}</span>
      <span className={cn('flex items-center gap-1', text)}>
        <Icon aria-hidden="true" className="size-3 shrink-0" />
        {word}
      </span>
    </li>
  )
}

// The end of a round's title line: what happened to the round as a whole.
function Note({ round }: { round: SceneRound }) {
  if (round.verified) {
    return (
      <span className="flex items-center gap-1 rounded-full border border-success bg-success-bg px-2 font-semibold text-success" data-slot="verify-status">
        <CircleCheckBig aria-hidden="true" className="size-3 shrink-0" />
        {statusName}
      </span>
    )
  }
  if (round.waiting) return <span className="text-muted-foreground">Waiting</span>
  return round.merged && <span className="text-muted-foreground">{`Commit ${round.merged} merged`}</span>
}

function Round({ round, shown }: { round: SceneRound; shown: boolean }) {
  return (
    <li
      className={cn(
        'm-0 flex flex-col gap-1.5 rounded-lg border border-border-subtle bg-card p-2 text-xs leading-4 text-card-foreground',
        'motion-safe:transition-[opacity,visibility] motion-safe:duration-500',
        // A round keeps its space before it starts, so no step moves anything.
        !shown && 'invisible opacity-0',
      )}
      data-round={round.number}
      data-shown={shown}
    >
      <p className="m-0 flex h-5 items-center justify-between gap-2">
        <span className="font-semibold text-foreground">{`Round ${round.number} · commit ${round.commit}`}</span>
        <Note round={round} />
      </p>
      <ol className="m-0 grid list-none grid-cols-3 gap-1.5 p-0">
        {stageNames.map((name) => (
          <Stage key={name} name={name} state={round.stages[name]} />
        ))}
      </ol>
    </li>
  )
}

/**
 * The animation on Verification: rounds of test, deploy and e2e as new commits
 * merge, up to the pass that writes the commit status.
 */
export function VerificationAnimation() {
  const figure = useRef<HTMLElement>(null)
  const { step, state, toggle } = useAnimationSteps(figure, STEP_MS, STATIC_STEP)
  const rounds = sceneAt(step)
  return (
    <AnimationFrame ref={figure} name="verification" caption={caption} description={description} state={state} step={step} onToggle={toggle}>
      <ol className="m-0 flex list-none flex-col gap-2 p-0">
        {/* The finished board has every round, which sizes the ones still to come. */}
        {sceneAt(STATIC_STEP).map((last, i) => (
          <Round key={last.number} round={rounds[i] ?? last} shown={i < rounds.length} />
        ))}
      </ol>
    </AnimationFrame>
  )
}
