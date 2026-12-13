import { stationCaption, stationDiagram } from '@/app/lib/station-diagram'

import { Diagram } from './diagram'

/** The station of the Stations page: nibfin-host, its two kinds of jobs inside one resource budget, and its outbound link to the Nibfin Worker. */
export function StationDiagram() {
  return (
    <Diagram
      spec={stationDiagram}
      name="station"
      {...stationCaption}
    />
  )
}
