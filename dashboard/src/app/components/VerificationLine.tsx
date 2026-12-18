import { CircleCheckBig, CloudUpload, FlaskConical, GitMerge, ListChecks, Route, TriangleAlert, Wrench } from 'lucide-react'

import { Diagram, type DiagramSpec } from './diagram'

// verificationLine is the line that runs after a merge in after-merge mode:
// test, deploy and e2e in order, a pass that sets the commit status, and a
// stage that fails twice (it is run once more after the first failure) opening
// a request which Scope routes to a fix.
export const verificationLine: DiagramSpec = {
  kinds: [
    { id: 'stage', title: 'A stage you declare', description: 'Skipped when not declared; each starts only after the one before passes.', icon: ListChecks, tone: 'primary' },
    { id: 'pass', title: 'Pass', description: 'The commit status is set to success.', icon: CircleCheckBig, tone: 'success' },
    { id: 'fail', title: 'Failure', description: 'A stage that failed twice opens a request that the same pipeline fixes.', icon: TriangleAlert, tone: 'warning' },
  ],
  kindsTitle: 'What each step is',
  nodes: [
    { id: 'merge', title: 'Merge', detail: 'a commit reaches the default branch', icon: GitMerge },
    { id: 'test', title: 'test', detail: 'full tests', icon: FlaskConical, kinds: ['stage'] },
    { id: 'deploy', title: 'deploy', detail: 'your production deployment', icon: CloudUpload, kinds: ['stage'] },
    { id: 'e2e', title: 'e2e', detail: 'end-to-end tests', icon: FlaskConical, kinds: ['stage'] },
    { id: 'verified', title: 'Verified', detail: 'commit status', badges: ['Nibfin · verify'], icon: CircleCheckBig, kinds: ['pass'] },
    { id: 'request', title: 'Failure', detail: 'a request opens with the stage, both runs and the commit range', badges: ['request'], icon: TriangleAlert, kinds: ['fail'] },
    { id: 'scope', title: 'Scope', detail: 'finds the likely cause and its first Assignee', icon: Route },
    { id: 'fix', title: 'Fix delivered', detail: 'the next round verifies it', icon: Wrench },
  ],
  edges: [
    { from: 'merge', to: 'test' },
    { from: 'test', to: 'deploy' },
    { from: 'deploy', to: 'e2e' },
    { from: 'e2e', to: 'verified', label: 'passes' },
    { from: 'test', to: 'request', label: 'fails twice' },
    { from: 'deploy', to: 'request', label: 'fails twice' },
    { from: 'e2e', to: 'request', label: 'fails twice' },
    { from: 'request', to: 'scope' },
    { from: 'scope', to: 'fix' },
  ],
}

// The figure's title and description, shared with the site's text version.
export const verificationCaption = {
  title: 'The verification line',
  description: 'After a merge, test, deploy and e2e run in order. A pass sets the commit status; a failed stage runs once more, and a second failure opens a request that Scope routes to a fix.',
}

/** The verification line after a merge, and how a failure reaches a fix. */
export function VerificationLine() {
  return (
    <Diagram
      flow
      name="verification-line"
      spec={verificationLine}
      {...verificationCaption}
    />
  )
}
