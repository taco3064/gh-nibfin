import { Bot, Cloud, FileText, FolderGit2, FolderPlus, Puzzle, Rocket, ServerCog, Sparkles, User, Users } from 'lucide-react'

import type { DiagramSpec } from '@/app/components/diagram'

// Who does each step of the route from an empty account to the first delivered
// Issue. The five setup steps carry the names and order Get started gives them.
const kinds: NonNullable<DiagramSpec['kinds']> = [
  { id: 'claude', title: 'Claude', description: 'Claude does it in the chat and writes only after you confirm.', icon: Sparkles, tone: 'primary' },
  { id: 'you', title: 'Only you', description: 'Sign-ins, App consent, your own terminal and GitHub settings.', icon: User, tone: 'warning' },
  { id: 'plugin', title: 'Claude Code plugin', description: 'Claude can do this part only in Claude Code with the nibfin plugin.', icon: Puzzle, tone: 'info' },
]

const steps: DiagramSpec['nodes'] = [
  { id: 'repo', title: 'Create a repository', detail: 'you on GitHub, or Claude Code with the plugin', icon: FolderPlus, kinds: ['plugin'] },
  { id: 'connector', title: 'Add the Nibfin connector', detail: 'you, in Claude', icon: Cloud, kinds: ['you'] },
  { id: 'app', title: 'Install the Nibfin App', detail: 'Claude links; you install', icon: Bot, kinds: ['claude', 'you'] },
  { id: 'init', title: 'Prepare the repository', detail: 'Claude runs init; you confirm', icon: FolderGit2, kinds: ['claude'] },
  { id: 'station', title: 'Add a station', detail: 'you, in your own terminal', icon: ServerCog, kinds: ['you'] },
  { id: 'collaborators', title: 'Collaborators only', detail: 'an admin, on GitHub', icon: Users, kinds: ['you'] },
  { id: 'proposal', title: 'Write a Proposal', detail: 'now or later, in the chat; drafting from code needs the plugin', icon: FileText, kinds: ['claude', 'plugin'] },
  { id: 'plan', title: 'Plan and publish', detail: 'Claude plans; you confirm', icon: Rocket, kinds: ['claude'] },
]

export const growHelperFlow: DiagramSpec = {
  nodes: steps,
  edges: steps.slice(1).map((step, i) => ({ from: steps[i].id, to: step.id })),
  kinds,
  kindsTitle: 'Who does it',
  wrap: 3,
}

// The figure's title and description, shared with the site's text version.
export const growHelperCaption = {
  title: 'From an empty account to the first delivered Issue',
  description: 'Create a repository, take the five setup steps, write a Proposal, then plan and publish. You can write the Proposal later; write it first for longer development or many Issues at once. Each step is marked as done by Claude, only by you, or by Claude only with the plugin.',
}
