import { verificationCaption, verificationLine } from './VerificationLine'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const verificationLineText = () => serialize(figureBlocks(verificationLine, verificationCaption))
