import { stationDiagram } from '@/app/lib/station-diagram'

import { Diagram } from './diagram'

/** The station of the Stations page: nibfin-host, its two kinds of jobs inside one resource budget, and its outbound link to the Nibfin Worker. */
export function StationDiagram() {
  return (
    <Diagram
      spec={stationDiagram}
      name="station"
      title="A station"
      description="nibfin-host on your machine runs the concurrent jobs and the verification jobs within one resource budget, and only connects out to the Nibfin Worker, which holds the queue."
    />
  )
}
