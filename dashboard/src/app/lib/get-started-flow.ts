import { Bot, Download, FolderGit2, KeyRound, LogIn, Play, ServerCog, ShieldCheck, UserCog, Users } from 'lucide-react'

import type { DiagramSpec } from '@/app/components/diagram'

// The seven steps of Get started, marked by how often each one is done.
const kinds: NonNullable<DiagramSpec['kinds']> = [
  { id: 'account', title: 'Once per account or machine', description: 'Steps 1 to 4.', icon: UserCog, tone: 'info' },
  { id: 'repo', title: 'Once per repository', description: 'Steps 5 and 6.', icon: FolderGit2, tone: 'primary' },
  { id: 'issue', title: 'For each Issue', description: 'Step 7.', icon: Play, tone: 'success' },
]

const steps: DiagramSpec['nodes'] = [
  { id: 'install', title: '1. Install gh nibfin', detail: 'gh extension install', icon: Download, kinds: ['account'] },
  { id: 'app', title: '2. Install the Nibfin App', detail: 'gh nibfin setup', icon: Bot, kinds: ['account'] },
  { id: 'station', title: '3. Add a station', detail: 'gh nibfin station add', icon: ServerCog, kinds: ['account'] },
  { id: 'login', title: '4. Log in', detail: 'gh nibfin login', icon: LogIn, kinds: ['account'] },
  { id: 'init', title: '5. Prepare the repository', detail: 'gh nibfin init', icon: FolderGit2, kinds: ['repo'] },
  { id: 'collab', title: '6. Collaborators only', detail: 'one setting on GitHub', icon: ShieldCheck, kinds: ['repo'] },
  { id: 'run', title: '7. Run the first Issue', detail: 'label, assign, watch', icon: Play, kinds: ['issue'] },
]

export const getStartedFlow: DiagramSpec = {
  nodes: steps,
  edges: steps.slice(1).map((step, i) => ({ from: steps[i].id, to: step.id })),
  kinds,
  kindsTitle: 'How often',
  wrap: 4,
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
  title: 'The seven steps',
  description: 'Seven steps from installing gh nibfin to the first Issue, in order.',
}

// The figure's title and description, shared with the site's text version.
export const organizationCaption = {
  title: 'Installing in an organization',
  description: 'An admin installs the App once, then each member adds a station and runs init.',
}
