import { stationCaption, stationDiagram } from '@/app/lib/station-diagram'

import { Diagram } from './diagram'
import { StationAnimation } from './StationAnimation'

/**
 * The station of the Stations page: nibfin-host, its two kinds of jobs inside
 * one resource budget, and its outbound link to the Nibfin Worker, followed by
 * the animation of waiting Jobs taking its concurrent jobs.
 */
export function StationDiagram() {
  return (
    <>
      <Diagram
        spec={stationDiagram}
        name="station"
        {...stationCaption}
      />
      <div className="not-content mt-6">
        <StationAnimation />
      </div>
    </>
  )
}
