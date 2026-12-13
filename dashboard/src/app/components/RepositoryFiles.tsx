import { Diagram } from './diagram'
import { repositoryFilesCaption, repositoryFiles } from '@/app/lib/repository-files'

/** The files Nibfin reads in a repository and the GitHub rules on its default branch. */
export function RepositoryFiles() {
  return (
    <Diagram
      name="repository-files"
      spec={repositoryFiles}
      {...repositoryFilesCaption}
    />
  )
}
