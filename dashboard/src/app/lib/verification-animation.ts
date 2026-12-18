// The scene of the animation on Verification: three rounds of the verification
// line as commits keep merging. A merge interrupts the first round's test, a
// merge during the second round's deployment lets it finish and skips e2e, and
// the third round passes and writes the commit status. The commits are invented.
//
// The scene is a pure function of a step number. A round appears when the merge
// that calls for it arrives and stays; the finished board then holds before the
// loop starts again.

export const stageNames = ['test', 'deploy', 'e2e'] as const
export const statusName = 'Nibfin · verify'

export type StageName = (typeof stageNames)[number]
export type StageState = 'idle' | 'running' | 'passed' | 'interrupted' | 'skipped'

export interface SceneRound {
  number: number
  commit: string
  // Called for by a merge, but the round before it has not ended.
  waiting: boolean
  // The commit that merged while this round was running.
  merged: string | null
  stages: Record<StageName, StageState>
  // The commit status is written.
  verified: boolean
}

// The steps of one loop at which each event happens.
const B_MERGES_AT = 1
const SECOND_STARTS_AT = 2
const C_MERGES_AT = 4
const SECOND_ENDS_AT = 5
const THIRD_STARTS_AT = 6
const VERIFIED_AT = 9
// How many further steps the finished board stays.
const HOLD = 3
const LOOP = VERIFIED_AT + HOLD + 1

/**
 * The step shown under reduced motion and before the script runs: the finished
 * board, at the end of its hold, so the first move starts the story.
 */
export const STATIC_STEP = LOOP - 1

// stagesAt is a round in which every stage passes, one per step from its start.
function stagesAt(steps: number): Record<StageName, StageState> {
  const state = (i: number): StageState => (steps > i ? 'passed' : steps === i ? 'running' : 'idle')
  return { test: state(0), deploy: state(1), e2e: state(2) }
}

function firstRound(at: number): SceneRound {
  const interrupted = at >= B_MERGES_AT
  return {
    number: 1,
    commit: 'A',
    waiting: false,
    merged: interrupted ? 'B' : null,
    stages: { test: interrupted ? 'interrupted' : 'running', deploy: 'idle', e2e: 'idle' },
    verified: false,
  }
}

function secondRound(at: number): SceneRound {
  // A merge never cuts the deployment in half: it keeps running until it ends,
  // and e2e does not follow it.
  const stages: SceneRound['stages'] =
    at >= SECOND_ENDS_AT ? { test: 'passed', deploy: 'passed', e2e: 'skipped' } : stagesAt(Math.min(at - SECOND_STARTS_AT, 1))
  return {
    number: 2,
    commit: 'B',
    waiting: at < SECOND_STARTS_AT,
    merged: at >= C_MERGES_AT ? 'C' : null,
    stages,
    verified: false,
  }
}

function thirdRound(at: number): SceneRound {
  return {
    number: 3,
    commit: 'C',
    waiting: at < THIRD_STARTS_AT,
    merged: null,
    stages: stagesAt(at - THIRD_STARTS_AT),
    verified: at >= VERIFIED_AT,
  }
}

/** sceneAt is the rounds the animation shows at a step of 0 or more. */
export function sceneAt(step: number): SceneRound[] {
  const at = step % LOOP
  const rounds = [firstRound(at)]
  if (at >= B_MERGES_AT) rounds.push(secondRound(at))
  if (at >= C_MERGES_AT) rounds.push(thirdRound(at))
  return rounds
}

export const caption = 'An example: three rounds of the verification line while new commits merge.'

/** The animation in words, the same whatever step it is on. */
export const description = [
  'Each round runs test, deploy and e2e in order on the newest commit, and a stage starts only after the one before it passes.',
  'Round 1 runs on commit A. Commit B merges during test, so test is interrupted at once and a new round follows.',
  'Round 2 runs on commit B and test passes. Commit C merges during deploy, so deploy finishes, e2e is skipped and a new round follows.',
  `Round 3 runs on commit C. test, deploy and e2e all pass, and Nibfin writes the commit status ${statusName} on commit C.`,
  'A new merge during e2e interrupts it too.',
  'The passing round covers every merge since the last verified commit.',
]
