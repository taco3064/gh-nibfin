import { useRef } from 'react'

import { cn } from '@/lib/utils'
import { AnimationFrame } from '@/app/components/animation/AnimationFrame'
import { useAnimationSteps } from '@/app/components/animation/use-animation-steps'
import { RollingNumber } from '@/app/components/live/RollingNumber'
import { caption, description, ROWS, sceneAt, stages, STATIC_STEP, type Message, type SceneIssue } from '@/app/lib/home-animation'

const STEP_MS = 1600

const panel = 'min-w-0 rounded-lg border border-border-subtle bg-card p-2 text-card-foreground'

function Bubble({ message, earlier }: { message: Message; earlier: boolean }) {
  const you = message.from === 'you'
  return (
    <p
      className={cn(
        'm-0 max-w-[95%] rounded-lg border px-2 py-1 text-xs leading-snug text-foreground',
        you ? 'self-end border-border-subtle bg-muted' : 'self-start border-primary bg-background',
        // A narrow screen has room for the current exchange only.
        earlier && 'hidden @lg:block',
      )}
      data-slot="chat-message"
      data-from={message.from}
    >
      <span className="font-semibold">{you ? 'You' : 'Claude'}: </span>
      {message.text}
    </p>
  )
}

function IssueRow({ issue }: { issue: SceneIssue }) {
  const delivered = issue.stage === stages.length - 1
  return (
    <div className="absolute inset-x-0 flex h-12 flex-col justify-center gap-0.5" style={{ top: `${issue.row * 3}rem` }} data-slot="scene-issue" data-issue={issue.number} data-stage={stages[issue.stage]}>
      <p className="m-0 flex justify-between gap-2 text-xs leading-4">
        <span className="truncate text-muted-foreground">{issue.title}</span>
        {issue.blockedBy !== null && <span className="shrink-0 font-medium text-warning" data-slot="blocked-by">Blocked by #{issue.blockedBy}</span>}
      </p>
      <div className="rounded-full bg-muted">
        {/* One fifth of the track, moved along it by whole widths. */}
        <div className="flex w-1/5 justify-center ease-out motion-safe:transition-transform motion-safe:duration-700" style={{ transform: `translateX(${issue.stage * 100}%)` }}>
          <span
            className={cn(
              'rounded-full border bg-background px-2 text-xs leading-5 font-medium tabular-nums',
              delivered ? 'border-success text-success' : issue.blockedBy !== null ? 'border-warning text-warning' : 'border-primary text-foreground',
            )}
          >
            #{issue.number}
          </span>
        </div>
      </div>
    </div>
  )
}

/**
 * The Home page's opening animation: a chat with Claude, and the Issues it
 * opens moving through the stages to delivery.
 */
export function HomeAnimation() {
  const figure = useRef<HTMLElement>(null)
  const { step, state, toggle } = useAnimationSteps(figure, STEP_MS, STATIC_STEP)
  const { messages, issues, delivered } = sceneAt(step)
  const current = messages[messages.length - 1].exchange
  return (
    <AnimationFrame ref={figure} name="home" caption={caption} description={description} state={state} step={step} onToggle={toggle}>
      <div className="grid grid-cols-1 gap-2 @lg:grid-cols-[2fr_3fr]">
        <div className={cn('flex h-24 flex-col justify-end gap-1.5 overflow-hidden @lg:h-auto', panel)} data-slot="chat">
          {messages.map((m) => (
            <Bubble key={m.id} message={m} earlier={m.exchange !== current} />
          ))}
        </div>
        <div className={panel} data-slot="board">
          <p className="m-0 mb-1 flex items-center justify-end gap-1.5 text-xs text-muted-foreground" data-slot="delivered-count">
            Delivered
            <RollingNumber value={delivered} className="text-base leading-none font-semibold text-foreground" />
          </p>
          <ol className="m-0 grid list-none grid-cols-5 p-0 text-center text-xs font-medium text-foreground" data-slot="stages">
            {stages.map((s) => (
              <li key={s} className="m-0">{s}</li>
            ))}
          </ol>
          <div className="relative overflow-hidden" style={{ height: `${ROWS * 3}rem` }}>
            {issues.map((i) => (
              <IssueRow key={i.number} issue={i} />
            ))}
          </div>
        </div>
      </div>
    </AnimationFrame>
  )
}
