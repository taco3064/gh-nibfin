import { architecture } from '@/app/lib/architecture'

import { Diagram } from './diagram'

/** The architecture figure of How it works: how an event reaches a job container, and where the App's key and secret are. */
export function ArchitectureDiagram() {
  return (
    <Diagram
      spec={architecture}
      name="architecture"
      title="Where Nibfin runs"
      description="Your tools, GitHub, the Owner's Cloudflare account and your host: repository events go through the Nibfin App and Nibfin Worker to nibfin-host, which starts the Job containers. The App private key and webhook secret are only in the Worker. The lists below say the same in text."
    />
  )
}
