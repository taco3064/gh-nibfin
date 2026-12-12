import { Diagram } from './diagram'
import { repositoryFiles } from '@/app/lib/repository-files'

/** The files Nibfin reads in a repository and the GitHub rules on its default branch. */
export function RepositoryFiles() {
  return (
    <Diagram
      name="repository-files"
      spec={repositoryFiles}
      title="What Nibfin reads in a repository"
      description="Four places in the repository and two rules on GitHub."
    />
  )
}
