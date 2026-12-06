import { useEffect } from 'react'

import { useRepoStatus, type RepoStatus } from '@/lib/use-repo-status'
import type { HostJob } from '@/lib/status'

// useSlotIssue reads the repository of a busy slot's job through the status
// read route, so the slot can show the job's Issue. It reads again for a new
// job and does nothing for a job without an Issue.
export function useSlotIssue(githubHost: string, job?: HostJob): RepoStatus {
  const status = useRepoStatus()
  const { open } = status
  const id = job?.id
  const repo = job?.repo
  const issue = job?.issue
  useEffect(() => {
    if (id && issue && repo && githubHost) open(`${githubHost}/${repo}`)
  }, [githubHost, id, repo, issue, open])
  return status
}
