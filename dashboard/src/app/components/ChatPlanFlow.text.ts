import { chatPlanCaption, chatPlanFlow } from '@/app/lib/chat-plan-flow'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const chatPlanFlowText = () => serialize(figureBlocks(chatPlanFlow, chatPlanCaption))
