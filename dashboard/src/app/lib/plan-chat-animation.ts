// The scene of the animation on Plan work in a chat: the person asks for their
// status and gets the status card, hands over a task and gets the plan card,
// then presses Publish and the planned Issues open. The requests, titles and
// numbers are invented examples.
//
// The scene is a pure function of a step number. One part appears per step and
// stays; the finished chat then holds before the loop starts again.

// The steps of one loop at which each part appears, in order.
const STATUS_REQUEST_AT = 0
const STATUS_CARD_AT = 1
const TASK_REQUEST_AT = 2
const PLAN_CARD_AT = 3
const PRESSED_AT = 4
const OPENED_AT = 5
// How many further steps the finished chat stays.
const HOLD = 3
const LOOP = OPENED_AT + HOLD + 1

/**
 * The step shown under reduced motion and before the script runs: the finished
 * chat, at the end of its hold, so the first move starts the story.
 */
export const STATIC_STEP = LOOP - 1

export interface PlanChatScene {
  statusRequest: boolean
  statusCard: boolean
  taskRequest: boolean
  planCard: boolean
  pressed: boolean
  opened: boolean
}

/** sceneAt is which parts the animation shows at a step of 0 or more. */
export function sceneAt(step: number): PlanChatScene {
  const at = step % LOOP
  return {
    statusRequest: at >= STATUS_REQUEST_AT,
    statusCard: at >= STATUS_CARD_AT,
    taskRequest: at >= TASK_REQUEST_AT,
    planCard: at >= PLAN_CARD_AT,
    pressed: at >= PRESSED_AT,
    opened: at >= OPENED_AT,
  }
}

export const requests = {
  status: 'Show my Nibfin status',
  task: 'Plan adding CSV export to the reports',
}

// The open Issues are the sum of the stage counts.
export const status = {
  stages: { shape: 2, deliver: 3 },
  stations: { busy: 2, total: 4 },
  needs: { number: 38, title: 'Choose a date format', reason: 'Waiting for your choice' },
}

// The second planned Issue waits for the first.
export const plan = [
  { number: 41, title: 'Export endpoint' },
  { number: 42, title: 'Export button' },
] as const

const open = status.stages.shape + status.stages.deliver
const [first, second] = plan

export const caption = 'A simplified example: ask for your status, hand over a task and publish the plan in the chat.'

/** The animation in words, the same whatever step it is on. */
export const description = [
  `You write "${requests.status}".`,
  `Claude shows the status card: ${open} open Issues (${status.stages.shape} in Shape, ${status.stages.deliver} in Deliver), ${status.stations.busy} of ${status.stations.total} station jobs busy, and one Issue that needs you: #${status.needs.number} "${status.needs.title}", ${status.needs.reason.toLowerCase()}.`,
  `You write "${requests.task}".`,
  `Claude shows the plan card with two planned Issues, "${first.title}" and "${second.title}", the second waiting for the first, and Publish.`,
  'You press Publish.',
  `The two Issues open as #${first.number} and #${second.number}, and #${second.number} shows "Blocked by #${first.number}".`,
]
