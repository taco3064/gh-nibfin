import { Diagram } from './diagram'
import { getStartedCaption, getStartedFlow, organizationCaption, organizationFlow } from '@/app/lib/get-started-flow'

/** The five setup steps of Get started, marked by how often each one is done. */
export function GetStartedFlow() {
  return (
    <Diagram
      flow
      name="get-started"
      spec={getStartedFlow}
      {...getStartedCaption}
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
      {...organizationCaption}
    />
  )
}
