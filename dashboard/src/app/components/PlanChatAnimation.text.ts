import { caption, description } from '@/app/lib/plan-chat-animation'
import { list, paragraph, serialize } from '@/app/llms/md'

/** The chat planning animation in words: its caption, then what happens in it. */
export const planChatAnimationText = () => serialize([paragraph(caption), list(description)])
