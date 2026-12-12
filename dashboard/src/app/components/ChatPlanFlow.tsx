import { Diagram } from './diagram'
import { chatPlanFlow } from '@/app/lib/chat-plan-flow'

/** The six steps of planning and publishing work in a chat. */
export function ChatPlanFlow() {
  return <Diagram flow name="chat-plan" spec={chatPlanFlow} title="Plan and publish in a chat" description="Six steps from the first discussion to the published Issues." />
}
