import { architectureCaption, architecture } from '@/app/lib/architecture'

import { Diagram } from './diagram'

/** The architecture figure of How it works: how an event reaches a job container, and where the App's key and secret are. */
export function ArchitectureDiagram() {
  return (
    <Diagram
      spec={architecture}
      name="architecture"
      {...architectureCaption}
    />
  )
}
