import { Diagram } from './diagram'
import { chatPlanCaption, chatPlanFlow } from '@/app/lib/chat-plan-flow'

/** The six steps of planning and publishing work in a chat. */
export function ChatPlanFlow() {
  return <Diagram flow name="chat-plan" spec={chatPlanFlow} {...chatPlanCaption} />
}
