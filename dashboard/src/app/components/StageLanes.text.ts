import { stageLanes, stageLanesCaption } from '@/app/lib/stage-lanes'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const stageLanesText = () => serialize(figureBlocks(stageLanes, stageLanesCaption, { layout: 'vertical' }))
