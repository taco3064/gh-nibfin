import { useRef, type ReactNode } from 'react'

import { cn } from '@/lib/utils'
import { AnimationFrame } from '@/app/components/animation/AnimationFrame'
import { ChatBubble } from '@/app/components/animation/ChatBubble'
import { useAnimationSteps } from '@/app/components/animation/use-animation-steps'
import { caption, description, plan, requests, sceneAt, status, STATIC_STEP } from '@/app/lib/plan-chat-animation'

const STEP_MS = 1600

const card = 'flex min-w-0 flex-col gap-1.5 rounded-lg border border-border-subtle bg-card p-2 text-xs leading-4 text-card-foreground'
const row = 'm-0 flex flex-col gap-0.5 rounded-md border border-border-subtle px-2 py-1'

// A part keeps its space while it is away, so no step moves anything.
const reveal = (shown: boolean) =>
  cn('motion-safe:transition-[opacity,visibility] motion-safe:duration-500', !shown && 'invisible opacity-0')

function Part({ name, shown, children }: { name: string; shown: boolean; children: ReactNode }) {
  return (
    <div className={cn('flex min-w-0 flex-col', reveal(shown))} data-part={name} data-shown={shown}>
      {children}
    </div>
  )
}

// Swap draws both faces in one place and shows one, so the space fits either.
function Swap({ second, from, to }: { second: boolean; from: ReactNode; to: ReactNode }) {
  return (
    <span className="grid">
      <span className={cn('col-start-1 row-start-1', reveal(!second))}>{from}</span>
      <span className={cn('col-start-1 row-start-1', reveal(second))}>{to}</span>
    </span>
  )
}

function CardTitle({ title }: { title: string }) {
  return (
    <p className="m-0 flex justify-between gap-2">
      <span className="font-semibold text-foreground">{title}</span>
      <span className="text-muted-foreground">Claude</span>
    </p>
  )
}

function StatusDrawing() {
  const { stages, stations, needs } = status
  const figures = [
    ['Open Issues', String(stages.shape + stages.deliver)],
    ['Station jobs busy', `${stations.busy} of ${stations.total}`],
  ]
  return (
    <div className={card} data-slot="scene-card">
      <CardTitle title="Your Issues" />
      <div className="grid grid-cols-2 gap-1.5">
        {figures.map(([term, value]) => (
          <p key={term} className={cn(row, 'bg-muted')}>
            <span className="text-muted-foreground">{term}</span>
            <span className="text-base font-semibold text-foreground tabular-nums">{value}</span>
          </p>
        ))}
      </div>
      <p className="m-0 text-muted-foreground">{`Shape ${stages.shape} · Deliver ${stages.deliver}`}</p>
      <p className="m-0 font-semibold text-foreground">Needs you (1)</p>
      <p className={row}>
        <span className="text-foreground">{`#${needs.number} ${needs.title}`}</span>
        <span className="font-medium text-warning">{needs.reason}</span>
      </p>
    </div>
  )
}

function PlanDrawing({ pressed, opened }: { pressed: boolean; opened: boolean }) {
  const [first] = plan
  return (
    <div className={card} data-slot="scene-card">
      <CardTitle title="Plan: CSV export" />
      {plan.map((issue, i) => (
        <p key={issue.number} className={row} data-slot="planned-issue">
          <span className="flex gap-1 text-foreground">
            <Swap second={opened} from="New" to={<span className="font-semibold tabular-nums">{`#${issue.number}`}</span>} />
            <span>{issue.title}</span>
          </span>
          {i === 0 ? (
            <Swap second={opened} from={<span className="text-muted-foreground">Starts first</span>} to={<span className="font-medium text-success">Open</span>} />
          ) : (
            <Swap
              second={opened}
              from={<span className="text-muted-foreground">Waits for the first</span>}
              to={<span className="font-medium text-warning">{`Open · Blocked by #${first.number}`}</span>}
            />
          )}
        </p>
      ))}
      {/* A drawing of a button: the scene holds nothing to focus or press. */}
      <span
        className={cn(
          'self-end rounded-md border border-primary px-3 py-1 text-center font-semibold motion-safe:transition-transform',
          opened ? 'text-foreground' : 'bg-primary text-primary-foreground',
          pressed && !opened && 'ring-2 ring-ring ring-offset-2 ring-offset-card motion-safe:scale-95',
        )}
        data-slot="publish"
        data-pressed={pressed}
      >
        <Swap second={opened} from="Publish" to="Published" />
      </span>
    </div>
  )
}

/**
 * The animation on Plan work in a chat: a status request and its card, then a
 * task, its plan card and the Issues that Publish opens.
 */
export function PlanChatAnimation() {
  const figure = useRef<HTMLElement>(null)
  const { step, state, toggle } = useAnimationSteps(figure, STEP_MS, STATIC_STEP)
  const scene = sceneAt(step)
  return (
    <AnimationFrame ref={figure} name="plan-chat" caption={caption} description={description} state={state} step={step} onToggle={toggle}>
      <div className="grid grid-cols-1 items-start gap-2 @lg:grid-cols-2">
        <div className="flex min-w-0 flex-col gap-1.5">
          <Part name="status-request" shown={scene.statusRequest}>
            <ChatBubble from="you" text={requests.status} />
          </Part>
          <Part name="status-card" shown={scene.statusCard}>
            <StatusDrawing />
          </Part>
        </div>
        <div className="flex min-w-0 flex-col gap-1.5">
          <Part name="task-request" shown={scene.taskRequest}>
            <ChatBubble from="you" text={requests.task} />
          </Part>
          <Part name="plan-card" shown={scene.planCard}>
            <PlanDrawing pressed={scene.pressed} opened={scene.opened} />
          </Part>
        </div>
      </div>
    </AnimationFrame>
  )
}
