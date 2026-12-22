import {
  Bot,
  CircleCheckBig,
  CircleDot,
  GitMerge,
  PencilRuler,
  Search,
  Settings2,
  UserRound,
  Workflow,
  Wrench,
} from 'lucide-react'

import type { DiagramSpec } from '@/app/components/diagram'

// The six steps of one Issue, each marked with its stage or actor, and who acts
// at each, as the How it works page describes the default
// after-merge delivery mode: agents do the Shape, Deliver and review work;
// GitHub performs the merge; Nibfin itself, starting no agent, publishes, opens
// the pull request, labels, closes and wakes; a person steers with labels and
// reviews.
const kinds: NonNullable<DiagramSpec['kinds']> = [
  {
    id: 'agent',
    title: 'Agent work',
    description: 'The Shape Author and Validator, the Writer and Acceptor, the reviewer.',
    icon: Bot,
    tone: 'primary',
  },
  {
    id: 'github',
    title: 'GitHub',
    description: 'The merge under the repository’s rules.',
    icon: Workflow,
    tone: 'info',
  },
  {
    id: 'nibfin',
    title: 'Nibfin, no agent',
    description:
      'Publishes the Shape and adds shaped, opens the pull request, writes the delivered comment, adds delivered, closes the Issue and wakes the Issues it blocked.',
    icon: Settings2,
    tone: 'success',
  },
  {
    id: 'person',
    title: 'A person’s control point',
    description:
      'Adds scope or request and an Assignee, can stop any step with pause, is asked when Nibfin adds pending, and gives the required reviews.',
    icon: UserRound,
    tone: 'warning',
  },
]

const steps: DiagramSpec['nodes'] = [
  {
    id: 'issue',
    title: 'Issue',
    detail: 'You, or the Scope stage for a request: scope or request label, then one Assignee',
    badges: ['scope', 'request'],
    icon: CircleDot,
    kinds: ['person'],
  },
  {
    id: 'shape',
    title: 'Shape',
    detail: 'Shape stage: Author, then Validator, then Shape published',
    badges: ['shaped'],
    icon: PencilRuler,
    kinds: ['agent', 'nibfin'],
  },
  {
    id: 'deliver',
    title: 'Deliver',
    detail: 'Deliver stage: Writer, then Acceptor, then pull request',
    icon: Wrench,
    kinds: ['agent', 'nibfin'],
  },
  { id: 'review', title: 'Review', detail: 'Review stage: the reviewer checks against the Shape', icon: Search, kinds: ['agent'] },
  {
    id: 'merge',
    title: 'Merge',
    detail: 'Part of the Review stage: merged into the base, after required reviews',
    icon: GitMerge,
    kinds: ['github', 'person'],
  },
  {
    id: 'delivered',
    title: 'Delivered',
    detail: 'Nibfin, after the merge: delivered comment and label, then Issue closed, then downstream Issues woken',
    badges: ['delivered'],
    icon: CircleCheckBig,
    kinds: ['nibfin'],
  },
]

// issueFlow is the path of an Issue from scope to delivery, as How it works draws it.
export const issueFlow: DiagramSpec = {
  nodes: steps,
  edges: steps.slice(1).map((step, i) => ({ from: steps[i].id, to: step.id })),
  kinds,
  kindsTitle: 'Who acts',
  wrap: 3,
}

// The figure's title and description, shared with the site's text version.
export const issueFlowCaption = {
  title: 'The six steps of one Issue',
  description:
    'Each step is marked with its stage and who acts. A person can stop any step with pause; when Nibfin adds pending, its Repair stage looks at the stop first, and Nibfin waits for a person when it cannot settle it.',
}
