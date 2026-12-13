import { selfRepairFlow, selfRepairFlowCaption } from '@/app/lib/self-repair-flow'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const selfRepairFlowText = () => serialize(figureBlocks(selfRepairFlow, selfRepairFlowCaption))
