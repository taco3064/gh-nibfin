import { Bot, Building2, FolderGit2, KeyRound, Monitor, Plug, ServerCog, ShieldCheck, Users } from 'lucide-react'

import type { DiagramSpec } from '@/app/components/diagram'

// The five setup steps of Get started, marked by how often each one is done;
// each step's detail says who acts. Running the first Issue comes after them
// and is not a setup step.
const kinds: NonNullable<DiagramSpec['kinds']> = [
  { id: 'person', title: 'Once per person', description: 'Step 1.', icon: Users, tone: 'success' },
  { id: 'account', title: 'Once per account or organization', description: 'Step 2.', icon: Building2, tone: 'warning' },
  {
    id: 'repo',
    title: 'Once per repository',
    description: 'Each person who runs Issues there does step 3; an admin does step 5.',
    icon: FolderGit2,
    tone: 'primary',
  },
  { id: 'machine', title: 'Once per machine', description: 'Step 4.', icon: Monitor, tone: 'info' },
]

const steps: DiagramSpec['nodes'] = [
  { id: 'connector', title: '1. Add the Nibfin connector', detail: 'you, in Claude', icon: Plug, kinds: ['person'] },
  { id: 'app', title: '2. Install the Nibfin App', detail: 'Claude links; you install', icon: Bot, kinds: ['account'] },
  { id: 'init', title: '3. Prepare the repository', detail: 'Claude runs init; you confirm', icon: FolderGit2, kinds: ['repo'] },
  { id: 'station', title: '4. Add a station', detail: 'you, in your own terminal', icon: ServerCog, kinds: ['machine'] },
  { id: 'collab', title: '5. Collaborators only', detail: 'an admin, on GitHub', icon: ShieldCheck, kinds: ['repo'] },
]

export const getStartedFlow: DiagramSpec = {
  nodes: steps,
  edges: steps.slice(1).map((step, i) => ({ from: steps[i].id, to: step.id })),
  kinds,
  kindsTitle: 'How often',
  wrap: 3,
}

const orgSteps: DiagramSpec['nodes'] = [
  { id: 'admin', title: 'An admin installs the App', detail: 'from the link Claude gives', icon: KeyRound, kinds: ['admin'] },
  { id: 'connector', title: 'Each member adds the connector', detail: 'and signs in with GitHub', icon: Plug, kinds: ['member'] },
  { id: 'init', title: 'Each member has Claude run init', detail: 'for their repositories', icon: FolderGit2, kinds: ['member'] },
  { id: 'station', title: 'Each member adds a station', detail: 'in their own terminal', icon: ServerCog, kinds: ['member'] },
]

export const organizationFlow: DiagramSpec = {
  nodes: orgSteps,
  edges: orgSteps.slice(1).map((step, i) => ({ from: orgSteps[i].id, to: step.id })),
  kinds: [
    { id: 'admin', title: 'An organization admin', description: 'Once per organization.', icon: KeyRound, tone: 'warning' },
    { id: 'member', title: 'Each member', description: 'With their own sign-in and station.', icon: Users, tone: 'info' },
  ],
  kindsTitle: 'Who acts',
}

// The figure's title and description, shared with the site's text version.
export const getStartedCaption = {
  title: 'The setup steps',
  description: 'Five setup steps from adding the Nibfin connector to collaborator-only Issues, each marked with how often it is done and who does it.',
}

// The figure's title and description, shared with the site's text version.
export const organizationCaption = {
  title: 'Installing in an organization',
  description: 'An admin installs the App once, then each member adds the connector, has Claude run init and adds a station.',
}
