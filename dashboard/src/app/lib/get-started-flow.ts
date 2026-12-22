import { Bot, Building2, Download, FolderGit2, KeyRound, Monitor, ServerCog, ShieldCheck, Users } from 'lucide-react'

import type { DiagramSpec } from '@/app/components/diagram'

// The five setup steps of Get started, marked by how often each one is done.
// Running the first Issue comes after them and is not a setup step.
const kinds: NonNullable<DiagramSpec['kinds']> = [
  { id: 'machine', title: 'Once per machine', description: 'Steps 1 and 3.', icon: Monitor, tone: 'info' },
  { id: 'account', title: 'Once per account or organization', description: 'Step 2.', icon: Building2, tone: 'warning' },
  {
    id: 'repo',
    title: 'Once per repository',
    description: 'Each person who runs Issues there does step 4; an admin does step 5.',
    icon: FolderGit2,
    tone: 'primary',
  },
]

const steps: DiagramSpec['nodes'] = [
  { id: 'install', title: '1. Install gh nibfin', detail: 'gh extension install', icon: Download, kinds: ['machine'] },
  { id: 'app', title: '2. Install the Nibfin App', detail: 'gh nibfin setup', icon: Bot, kinds: ['account'] },
  { id: 'station', title: '3. Add a station', detail: 'station add, with login', icon: ServerCog, kinds: ['machine'] },
  { id: 'init', title: '4. Prepare the repository', detail: 'gh nibfin init', icon: FolderGit2, kinds: ['repo'] },
  { id: 'collab', title: '5. Collaborators only', detail: 'one setting on GitHub', icon: ShieldCheck, kinds: ['repo'] },
]

export const getStartedFlow: DiagramSpec = {
  nodes: steps,
  edges: steps.slice(1).map((step, i) => ({ from: steps[i].id, to: step.id })),
  kinds,
  kindsTitle: 'How often',
  wrap: 3,
}

const orgSteps: DiagramSpec['nodes'] = [
  { id: 'admin', title: 'An admin installs the App', detail: 'gh nibfin setup --org ORG', icon: KeyRound, kinds: ['admin'] },
  { id: 'station', title: 'Each member adds a station', detail: 'gh nibfin station add', icon: Users, kinds: ['member'] },
  { id: 'init', title: 'Each member runs init', detail: 'gh nibfin init -R ORG/REPO', icon: FolderGit2, kinds: ['member'] },
]

export const organizationFlow: DiagramSpec = {
  nodes: orgSteps,
  edges: orgSteps.slice(1).map((step, i) => ({ from: orgSteps[i].id, to: step.id })),
  kinds: [
    { id: 'admin', title: 'An organization admin', description: 'Once per organization.', icon: KeyRound, tone: 'warning' },
    { id: 'member', title: 'Each member', description: 'On their own machine.', icon: Users, tone: 'info' },
  ],
  kindsTitle: 'Who acts',
}

// The figure's title and description, shared with the site's text version.
export const getStartedCaption = {
  title: 'The setup steps',
  description: 'Five setup steps from installing gh nibfin to a prepared repository, each marked with how often it is done.',
}

// The figure's title and description, shared with the site's text version.
export const organizationCaption = {
  title: 'Installing in an organization',
  description: 'An admin installs the App once, then each member adds a station and runs init.',
}
