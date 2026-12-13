import { Diagram } from './diagram'
import { issueFlowCaption, issueFlow } from '@/app/lib/issue-flow'

/** The path of an Issue from scope to delivery, as a pipeline diagram with who acts at each step. */
export function IssueFlow() {
  return (
    <Diagram
      flow
      name="home-flow"
      spec={issueFlow}
      {...issueFlowCaption}
    />
  )
}
