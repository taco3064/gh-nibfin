import { Diagram } from './diagram'
import { selfRepairFlow } from '@/app/lib/self-repair-flow'

/** An illustration of a website error that is reported, fixed and deployed by Plus and Nibfin. */
export function SelfRepairFlow() {
  return (
    <Diagram
      flow
      name="self-repair"
      spec={selfRepairFlow}
      title="Illustration: an error fixes itself"
      description="Six steps from the error to its fix. This is not a record of a real run."
    />
  )
}
