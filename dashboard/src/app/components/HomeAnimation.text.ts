import { caption, description } from '@/app/lib/home-animation'
import { list, paragraph, serialize } from '@/app/llms/md'

/** The Home animation in words: its caption, then what happens in it. */
export const homeAnimationText = () => serialize([paragraph(caption), list(description)])
