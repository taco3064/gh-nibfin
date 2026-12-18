// The scene of the Stations page animation: agent Jobs wait, take the
// station's free places up to its concurrent job count, finish, and the next
// waiting Job takes the freed place. The Issue numbers are invented examples.
//
// The scene is a pure function of a step number. A Job starts every SPACING
// steps and takes the places in turn, so any step can be worked out directly.
// Job numbers keep rising, so the loop has no reset.

/** The example station's concurrent jobs. */
export const CONCURRENT_JOBS = 3
/** How many of the next waiting Jobs show. */
export const WAITING = 3

// The stages of a Job that runs an agent.
const stages = ['Deliver', 'Review', 'Shape'] as const

const SPACING = 3
// A Job holds its place for HOLD_STEPS, running and then done. The place is
// then free for one step, until the next Job in turn starts there.
const HOLD_STEPS = CONCURRENT_JOBS * SPACING - 1
// Jobs run for a long or a short time in turn. A long run lets every place be
// running at once for part of the loop. A short one is still done while another
// place is free.
const RUN_STEPS = [7, 5] as const
// Step 0 is this far into the timeline, so the first frame has a running Job, a
// done Job and a free place.
const START = 8
const FIRST_NUMBER = 121

/** The step shown under reduced motion and before the script runs. */
export const STATIC_STEP = 0

export interface StationJob {
  number: number
  stage: (typeof stages)[number]
}

export interface PlacedJob extends StationJob {
  state: 'running' | 'done'
}

export interface StationScene {
  // The next Jobs in line, first to start first.
  waiting: StationJob[]
  // One entry per place; null is a free place.
  places: (PlacedJob | null)[]
}

const job = (k: number): StationJob => ({ number: FIRST_NUMBER + k, stage: stages[k % stages.length] })

/** stationSceneAt is what the animation shows at a step of 0 or more. */
export function stationSceneAt(step: number): StationScene {
  const now = step + START
  const latest = Math.floor(now / SPACING)
  const places: StationScene['places'] = Array.from({ length: CONCURRENT_JOBS }, () => null)
  // Only the last Jobs, one for each place, can still hold one.
  for (let k = Math.max(0, latest - CONCURRENT_JOBS + 1); k <= latest; k++) {
    const age = now - k * SPACING
    if (age < HOLD_STEPS) {
      places[k % CONCURRENT_JOBS] = { ...job(k), state: age < RUN_STEPS[k % RUN_STEPS.length] ? 'running' : 'done' }
    }
  }
  const waiting = Array.from({ length: WAITING }, (_, i) => job(latest + 1 + i))
  return { waiting, places }
}

export const caption = `An example: a station with ${CONCURRENT_JOBS} concurrent jobs.`

/** The animation in words, the same whatever step it is on. */
export const description = [
  'Jobs wait for your station.',
  `The station runs up to ${CONCURRENT_JOBS} concurrent jobs at once in this example.`,
  'When a Job finishes, the next waiting Job takes its place.',
]
