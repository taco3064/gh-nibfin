import { Diagram } from './diagram'
import { growHelperCaption, growHelperFlow } from '@/app/lib/grow-helper-flow'

/** The route from an empty account to the first delivered Issue, marked by who does each step. */
export function GrowHelperFlow() {
  return (
    <Diagram
      flow
      name="grow-helper"
      spec={growHelperFlow}
      {...growHelperCaption}
    />
  )
}
