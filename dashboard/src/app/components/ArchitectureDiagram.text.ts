import { architecture, architectureCaption } from '@/app/lib/architecture'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const architectureDiagramText = () => serialize(figureBlocks(architecture, architectureCaption))
