import { Bot, CircleCheckBig, FilePen, GitPullRequestArrow, MessagesSquare, Search, UserRound } from 'lucide-react'

import type { DiagramSpec } from '@/app/components/diagram'

// The six steps of planning work in a chat, and who acts at each one.
const kinds: NonNullable<DiagramSpec['kinds']> = [
  { id: 'you', title: 'You', description: 'You discuss, decide and confirm.', icon: UserRound, tone: 'warning' },
  { id: 'claude', title: 'Claude', description: 'Claude investigates and prepares the changes.', icon: Bot, tone: 'info' },
  { id: 'publish', title: 'Publish tools', description: 'They preview, then create the Issues after you confirm.', icon: GitPullRequestArrow, tone: 'primary' },
]

const steps: DiagramSpec['nodes'] = [
  { id: 'discuss', title: 'Discuss', detail: 'what you want to build', icon: MessagesSquare, kinds: ['you'] },
  { id: 'investigate', title: 'Investigate', detail: 'Proposal, code and Issues', icon: Search, kinds: ['claude'] },
  { id: 'decide', title: 'Decide', detail: 'every question, in one go', icon: CircleCheckBig, kinds: ['you'] },
  { id: 'edit', title: 'Edit the Proposal', detail: 'previewed, written after you confirm', icon: FilePen, kinds: ['claude', 'you'] },
  { id: 'manifest', title: 'Confirm the manifest', detail: 'only when the plan is ready', icon: CircleCheckBig, kinds: ['you'] },
  { id: 'publish', title: 'Publish', detail: 'preview, confirm, then create Issues', icon: GitPullRequestArrow, kinds: ['publish'] },
]

export const chatPlanFlow: DiagramSpec = {
  nodes: steps,
  edges: steps.slice(1).map((step, i) => ({ from: steps[i].id, to: step.id })),
  kinds,
  kindsTitle: 'Who acts',
  wrap: 3,
}

// The figure's title and description, shared with the site's text version.
export const chatPlanCaption = {
  title: 'Plan and publish in a chat',
  description: 'Six steps from the first discussion to the published Issues.',
}
