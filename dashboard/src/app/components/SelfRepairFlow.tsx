import { Diagram } from './diagram'
import { selfRepairFlowCaption, selfRepairFlow } from '@/app/lib/self-repair-flow'

/** An illustration of a website error that is reported, fixed and deployed by Plus and Nibfin. */
export function SelfRepairFlow() {
  return (
    <Diagram
      flow
      name="self-repair"
      spec={selfRepairFlow}
      {...selfRepairFlowCaption}
    />
  )
}
