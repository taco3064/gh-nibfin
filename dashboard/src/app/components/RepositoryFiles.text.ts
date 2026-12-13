import { repositoryFiles, repositoryFilesCaption } from '@/app/lib/repository-files'
import { figureBlocks } from '@/app/llms/figure'
import { serialize } from '@/app/llms/md'

export const repositoryFilesText = () => serialize(figureBlocks(repositoryFiles, repositoryFilesCaption))
