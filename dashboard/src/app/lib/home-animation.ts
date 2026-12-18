// The scene of the Home page animation: a person asks Claude for something,
// Claude opens two Issues, and the Issues move through the stages while the
// next request arrives. The requests, titles and numbers are invented examples.
//
// The scene is a pure function of a step number. A request starts every
// PERIOD steps and its Issues follow fixed offsets from that start, so any
// step can be worked out directly. The example requests repeat while Issue
// numbers and the delivered count keep rising, so the loop has no reset.

export const stages = ['Scope', 'Shape', 'Deliver', 'Review', 'Delivered'] as const

export const examples = [
  { request: 'Add CSV export to the reports.', titles: ['Export endpoint', 'Export button'] },
  { request: 'Let people sign in with a passkey.', titles: ['Passkey storage', 'Passkey sign-in'] },
  { request: 'Send each team a weekly summary.', titles: ['Summary query', 'Weekly email'] },
  { request: 'Add a dark theme to settings.', titles: ['Theme colors', 'Theme switch'] },
] as const

const PERIOD = 5
// The steps after a request starts: Claude replies, then the Issues open.
const REPLY_AT = 1
const OPEN_AT = 2
// The first Issue moves one stage per step. The second waits in Scope until
// the first is delivered, then does the same.
const FIRST_DELIVERED_AT = OPEN_AT + stages.length - 1
const SECOND_DELIVERED_AT = FIRST_DELIVERED_AT + stages.length - 1
// How long a delivered Issue stays on the board.
const LINGER = 2
// Step 0 is this far into the timeline, so the first frame is already busy.
const START = 2 * PERIOD + OPEN_AT
const FIRST_NUMBER = 101
const EARLIER_DELIVERED = 24

/** The step shown under reduced motion and before the script runs. */
export const STATIC_STEP = 0

export interface Message {
  id: string
  from: 'you' | 'claude'
  // The request this message belongs to, rising with time.
  exchange: number
  text: string
}

export interface SceneIssue {
  number: number
  title: string
  // The index into stages.
  stage: number
  // The open Issue this one waits for.
  blockedBy: number | null
  // The board row, kept for as long as the Issue shows.
  row: number
}

export interface Scene {
  messages: Message[]
  issues: SceneIssue[]
  delivered: number
}

// Two requests' Issues can show at once, two rows each.
export const ROWS = 4

const times = (since: number) => (since < 0 ? 0 : Math.floor(since / PERIOD) + 1)

const stageAt = (moves: number) => Math.min(Math.max(moves, 0), stages.length - 1)

/** sceneAt is what the animation shows at a step of 0 or more. */
export function sceneAt(step: number): Scene {
  const now = step + START
  const latest = Math.floor(now / PERIOD)
  const messages: Message[] = []
  const issues: SceneIssue[] = []
  // Only the last few requests can still show, so the scene never grows.
  for (let k = Math.max(0, latest - 2); k <= latest; k++) {
    const age = now - k * PERIOD
    const { request, titles } = examples[k % examples.length]
    const first = FIRST_NUMBER + 2 * k
    const second = first + 1
    if (k >= latest - 1) {
      messages.push({ id: `${k}-you`, from: 'you', exchange: k, text: request })
      if (age >= REPLY_AT) {
        messages.push({ id: `${k}-claude`, from: 'claude', exchange: k, text: `Opened #${first} and #${second}. #${second} waits for #${first}.` })
      }
    }
    if (age < OPEN_AT) continue
    const row = (k % 2) * 2
    if (age < FIRST_DELIVERED_AT + LINGER) {
      issues.push({ number: first, title: titles[0], stage: stageAt(age - OPEN_AT), blockedBy: null, row })
    }
    if (age < SECOND_DELIVERED_AT + LINGER) {
      issues.push({
        number: second,
        title: titles[1],
        stage: stageAt(age - FIRST_DELIVERED_AT),
        blockedBy: age < FIRST_DELIVERED_AT ? first : null,
        row: row + 1,
      })
    }
  }
  const delivered = EARLIER_DELIVERED + times(now - FIRST_DELIVERED_AT) + times(now - SECOND_DELIVERED_AT)
  return { messages, issues, delivered }
}

export const caption = 'An example: you talk to Claude, and the Issues it opens keep moving to delivery.'

/** The animation in words, the same whatever step it is on. */
export const description = [
  `You ask Claude for something in a chat, for example "${examples[0].request}"`,
  'Claude replies and opens the Issues for it.',
  `Each Issue moves through ${stages.slice(0, -1).join(', ')} to ${stages.at(-1)}.`,
  'An Issue that shows "Blocked by" waits until the Issue it names is delivered, then moves on.',
  `When few Issues are active, you give Claude the next request, for example "${examples[1].request}"`,
  'The delivered count keeps rising.',
]
