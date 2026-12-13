import { issueFlow, issueFlowCaption } from '@/app/lib/issue-flow'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const issueFlowText = () => serialize(figureBlocks(issueFlow, issueFlowCaption))
