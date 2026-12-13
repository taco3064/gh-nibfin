import { claudeRoutes, claudeRoutesCaption } from '@/app/lib/claude-routes'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const claudeRoutesText = () => serialize(figureBlocks(claudeRoutes, claudeRoutesCaption))
