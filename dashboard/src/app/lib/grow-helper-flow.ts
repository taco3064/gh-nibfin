import { Bot, FolderPlus, FolderGit2, FileText, Rocket, ServerCog, User, Sparkles } from 'lucide-react'

import type { DiagramSpec } from '@/app/components/diagram'

// Who does each step of the route from an empty account to the first delivered Issue.
const kinds: NonNullable<DiagramSpec['kinds']> = [
  { id: 'claude', title: 'Your Claude Code', description: 'Claude Code with the Nibfin MCP plugin does it.', icon: Sparkles, tone: 'primary' },
  { id: 'you', title: 'Only you', description: 'GitHub sign-in, App consent, Secrets, Claude sign-in and the first station add.', icon: User, tone: 'warning' },
]

const steps: DiagramSpec['nodes'] = [
  { id: 'repo', title: '1. Create a repository', detail: 'Claude creates it; you sign in to GitHub', icon: FolderPlus, kinds: ['claude', 'you'] },
  { id: 'app', title: '2. Add the Nibfin App', detail: 'Claude gets the link; you consent on GitHub', icon: Bot, kinds: ['claude', 'you'] },
  { id: 'init', title: '3. Run init', detail: 'Claude runs it', icon: FolderGit2, kinds: ['claude'] },
  { id: 'proposal', title: '4. Write a Proposal', detail: 'Claude drafts it with the plugin skills', icon: FileText, kinds: ['claude'] },
  { id: 'station', title: '5. Set up a station', detail: 'You run the first station add and sign in to Claude', icon: ServerCog, kinds: ['you'] },
  { id: 'plan', title: '6. Plan and publish', detail: 'Claude plans; you confirm the preview', icon: Rocket, kinds: ['claude', 'you'] },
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
  description: 'Six steps, each marked as done by your Claude Code, by you only, or split between the two.',
}
