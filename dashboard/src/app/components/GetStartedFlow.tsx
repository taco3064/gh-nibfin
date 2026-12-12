import { Diagram } from './diagram'
import { getStartedFlow, organizationFlow } from '@/app/lib/get-started-flow'

/** The seven steps of Get started, marked by how often each one is done. */
export function GetStartedFlow() {
  return (
    <Diagram
      flow
      name="get-started"
      spec={getStartedFlow}
      title="The seven steps"
      description="Seven steps from installing gh nibfin to the first Issue, in order."
    />
  )
}

/** The three steps of installing Nibfin in an organization. */
export function OrganizationFlow() {
  return (
    <Diagram
      flow
      name="organization"
      spec={organizationFlow}
      title="Installing in an organization"
      description="An admin installs the App once, then each member adds a station and runs init."
    />
  )
}
