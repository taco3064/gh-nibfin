import { stationCaption, stationDiagram } from '@/app/lib/station-diagram'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const stationDiagramText = () => serialize(figureBlocks(stationDiagram, stationCaption))
