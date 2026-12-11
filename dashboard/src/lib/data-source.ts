// The data source every Dashboard view and dialog reads and writes through.
// The Dashboard supplies the local server's (localSource, the default); a
// surface without that server supplies its own.

import { createContext, useContext } from 'react'

import type { Action, Change, ChangeOutcome } from '@/lib/issue'
import type { LiveEnd, LiveEvent } from '@/lib/live'
import { localSource } from '@/lib/local-source'
import type { Command } from '@/lib/operation'
import type { Loading } from '@/lib/partial'
import type { ApiError, CodeOutcome, Outcome, PlanOutcome, StreamLine, StreamOutcome } from '@/lib/session'
import type { PersonView } from '@/lib/status'

// IssueRef is the Issue whose run record a log belongs to: repo is
// HOST/OWNER/REPO.
export type IssueRef = { repo: string; number: number }

export interface DataSource {
  // commands is the argument schema of every runnable command, from which
  // the dialogs build their forms (Proposal R5.23).
  commands(): Promise<Outcome<Command[]>>
  // readStatus reads the person and host views (repo '') or one repository's
  // view. Each section read so far goes to onPartial with the sections still
  // loading; the outcome is the whole view.
  readStatus<T>(repo: string, onPartial: (result: unknown, loading: string[]) => void, signal?: AbortSignal): Promise<StreamOutcome<T>>
  // live is a stream that keeps the person view current. A source without it
  // is read once with readStatus('') and again on Refresh.
  live?(onEvent: (e: LiveEvent) => void, signal: AbortSignal): Promise<LiveEnd>
  // plan, apply, dropPlan and sendCode are the operation dialog's steps
  // (Proposal R9.21); sendCode hands a pasted code to a waiting login.
  plan<T>(command: string, body: unknown, onEvent: (l: StreamLine) => void, signal?: AbortSignal): Promise<PlanOutcome<T>>
  apply<T>(planId: string, confirm: boolean, onEvent: (l: StreamLine) => void, signal?: AbortSignal): Promise<StreamOutcome<T>>
  dropPlan(planId: string): Promise<void>
  sendCode(planId: string, code: string): Promise<CodeOutcome>
  // changeIssues pauses or resumes Issues without confirmation; the
  // read-back decides the result.
  changeIssues(action: Action, urls: readonly string[]): Promise<ChangeOutcome>
  // jobLog is one job's log, through its Issue's run record when issue is
  // given. A source without it offers no log.
  jobLog?(id: string, issue?: IssueRef): Promise<Outcome<string>>
  // localData is false for a source that reads nothing of the machine the
  // page runs on (memory, podman machine, provider logins, image, job
  // logs). The views then show none of those parts, not even as not read
  // (Proposal R14.17). Absent means true.
  localData?: false
}

// PersonSource is what the person and host views are shown from, as
// RepoSource is for the repository view.
export interface PersonSource {
  // data is the last person view read, or the part of the first read done
  // so far; a failed refresh keeps a complete read.
  data?: PersonView
  // loading names what of data is still being read; empty once complete.
  loading: Loading
  // readAt is the time in ms the data is known current at.
  readAt?: number
  reading: boolean
  readError?: ApiError
  refresh: () => void
  // onChanged applies confirmed changes; an empty list (unknown result)
  // reads the status again.
  onChanged: (changes: Change[]) => void
}

export const DataSourceContext = createContext<DataSource>(localSource())

export function useDataSource(): DataSource {
  return useContext(DataSourceContext)
}

// useLocalData is whether the source reads this machine's own data.
export function useLocalData(): boolean {
  return useContext(DataSourceContext).localData !== false
}
