import { caption, description } from '@/app/lib/verification-animation'
import { list, paragraph, serialize } from '@/app/llms/md'

/** The verification line animation in words: its caption, then what happens in it. */
export const verificationAnimationText = () => serialize([paragraph(caption), list(description)])
