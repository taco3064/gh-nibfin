import { growHelperCaption, growHelperFlow } from '@/app/lib/grow-helper-flow'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const growHelperFlowText = () => serialize(figureBlocks(growHelperFlow, growHelperCaption))
