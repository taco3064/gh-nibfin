// The data source of the local Dashboard: the routes of the server that
// serves the page, called with the open session.

import { cachedCommands } from '@/lib/commands'
import type { DataSource, IssueRef } from '@/lib/data-source'
import { changeIssues } from '@/lib/issue'
import { openLive } from '@/lib/live'
import { apiGetText, applyStream, deletePlan, planStream, readStatus, sendCode } from '@/lib/session'

// jobLogPath is the Dashboard route of one job's local log. With an Issue it
// is the route that serves only the job that Issue names as its run record.
export function jobLogPath(id: string, issue?: IssueRef): string {
  if (!issue) return `/api/job-log?id=${encodeURIComponent(id)}`
  const q = [`repo=${encodeURIComponent(issue.repo)}`, `number=${issue.number}`, `id=${encodeURIComponent(id)}`]
  return `/api/issue-run-log?${q.join('&')}`
}

// localSource sends its requests with fetcher, or else the page's fetch.
export function localSource(fetcher?: typeof fetch): DataSource {
  return {
    commands: () => cachedCommands(fetcher),
    readStatus: (repo, onPartial, signal) => readStatus(repo, onPartial, fetcher, signal),
    live: (onEvent, signal) => openLive(onEvent, signal, fetcher),
    plan: (command, body, onEvent, signal) => planStream(command, body, onEvent, fetcher, signal),
    apply: (planId, confirm, onEvent, signal) => applyStream(planId, confirm, onEvent, fetcher, signal),
    dropPlan: (planId) => deletePlan(planId, fetcher),
    sendCode: (planId, code) => sendCode(planId, code, fetcher),
    changeIssues: (action, urls) => changeIssues(action, urls, fetcher),
    jobLog: (id, issue) => apiGetText(jobLogPath(id, issue), fetcher),
  }
}
