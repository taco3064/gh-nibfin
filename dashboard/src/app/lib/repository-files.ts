import { FileCode2, FileJson, GitPullRequestArrow, Lock, ScrollText, ShieldCheck, Workflow } from 'lucide-react'

import type { DiagramSpec } from '@/app/components/diagram'

// What Nibfin reads from a repository and the default branch's rules on GitHub.
// Every node restates a fact the Repository settings page gives in full.
const kinds: NonNullable<DiagramSpec['kinds']> = [
  { id: 'file', title: 'A file you write', description: 'Kept in the repository and read by Nibfin.', icon: FileJson, tone: 'info' },
  { id: 'rule', title: 'A GitHub rule', description: 'Set on GitHub; gh nibfin init adds the branch protection, and required reviews are the repository’s own.', icon: ShieldCheck, tone: 'primary' },
  { id: 'locked', title: 'Agents never change it', description: 'A protected path: change it yourself, outside Nibfin.', icon: Lock, tone: 'warning' },
]

const nodes: DiagramSpec['nodes'] = [
  {
    id: 'settings',
    title: '.nibfin/settings.json',
    detail: 'tools, skills, models, offline limit, checks, verify, delivery mode',
    icon: FileJson,
    group: 'repo',
    kinds: ['file', 'locked'],
  },
  {
    id: 'containerfile',
    title: '.nibfin/Containerfile',
    detail: 'extra system packages for the Job environment',
    icon: FileCode2,
    group: 'repo',
    kinds: ['file', 'locked'],
  },
  {
    id: 'skills',
    title: 'Role skill files',
    detail: 'the files that skills names',
    icon: ScrollText,
    group: 'repo',
    kinds: ['file', 'locked'],
  },
  {
    id: 'workflows',
    title: '.github/workflows/',
    detail: 'the workflows that verify names',
    icon: Workflow,
    group: 'repo',
    kinds: ['file', 'locked'],
  },
  {
    id: 'ruleset',
    title: 'Default branch protection',
    detail: 'a pull request before merging, no force pushes',
    icon: ShieldCheck,
    group: 'github',
    kinds: ['rule'],
  },
  {
    id: 'reviews',
    title: 'Required reviews',
    detail: 'Nibfin waits for approvals when the ruleset asks',
    icon: GitPullRequestArrow,
    group: 'github',
    kinds: ['rule'],
  },
]

// repositoryFiles is the map at the top of the Repository settings page.
export const repositoryFiles: DiagramSpec = {
  nodes,
  edges: [
    { from: 'settings', to: 'skills', label: 'skills' },
    { from: 'settings', to: 'workflows', label: 'verify' },
    { from: 'ruleset', to: 'reviews' },
  ],
  groups: [
    { id: 'repo', title: 'In the repository' },
    { id: 'github', title: 'On GitHub' },
  ],
  kinds,
  kindsTitle: 'What it is',
}

// The figure's title and description, shared with the site's text version.
export const repositoryFilesCaption = {
  title: 'What Nibfin reads in a repository',
  description: 'Four places in the repository and two rules on GitHub.',
}
