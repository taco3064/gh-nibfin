import { Bot, Bug, CircleCheckBig, CircleDot, GitMerge, Rocket, Satellite, UserRound, Wrench } from 'lucide-react'

import type { DiagramSpec } from '@/app/components/diagram'

// How a website error can be fixed without anyone writing the report: Sentry
// records it, Nibfin Plus opens the request, Nibfin fixes, merges and deploys.
// It is an illustration, since no real website error has taken this path yet.
const kinds: NonNullable<DiagramSpec['kinds']> = [
  {
    id: 'signal',
    title: 'Sentry or Plus',
    description: 'Sentry records errors; Nibfin Plus opens the request.',
    icon: Satellite,
    tone: 'info',
  },
  {
    id: 'nibfin',
    title: 'Nibfin',
    description: 'Its agents write and review the fix; it merges and runs the deploy of the verification line.',
    icon: Bot,
    tone: 'primary',
  },
  {
    id: 'person',
    title: 'A person',
    description: 'Reads a request that could not be checked against the build, then removes pause.',
    icon: UserRound,
    tone: 'warning',
  },
]

const steps: DiagramSpec['nodes'] = [
  { id: 'error', title: 'Error in the website', detail: 'Sentry records it', icon: Bug, kinds: ['signal'] },
  {
    id: 'request',
    title: 'Plus opens Website error',
    detail: 'a request, assigned, paused if unchecked',
    badges: ['request', 'pause'],
    icon: CircleDot,
    kinds: ['signal', 'person'],
  },
  { id: 'fix', title: 'Nibfin fixes', detail: 'Scope, Shape, Deliver, review', icon: Wrench, kinds: ['nibfin'] },
  { id: 'merged', title: 'Merged', detail: 'the fix is on the default branch', icon: GitMerge, kinds: ['nibfin'] },
  { id: 'deployed', title: 'Deployed', detail: 'by the verification line’s deploy', icon: Rocket, kinds: ['nibfin'] },
  { id: 'gone', title: 'Error gone', detail: 'no new event', icon: CircleCheckBig, kinds: ['signal'] },
]

// selfRepairFlow is the example on the Extended uses page.
export const selfRepairFlow: DiagramSpec = {
  nodes: steps,
  edges: steps.slice(1).map((step, i) => ({ from: steps[i].id, to: step.id })),
  kinds,
  kindsTitle: 'Who acts',
  wrap: 3,
}

// The figure's title and description, shared with the site's text version.
export const selfRepairFlowCaption = {
  title: 'Illustration: an error fixes itself',
  description: 'Six steps from the error to its fix. This is not a record of a real run.',
}
