// The user's manual Issues on the status card: the Issues only a person can
// do, which view_person lists as `manualIssues` (Proposal R14.38). The result
// is external input. A list that was not read is named in a note, never shown
// as none, and a Worker that does not send the field leaves the card without
// the section.

import { englishText, type CardText } from '@/lib/card-text'
import type { ApiError } from '@/lib/status'

import { errorWords, list, type Rec } from './cards'

export interface ManualIssue {
  // repo is OWNER/REPO.
  repo: string
  number: number
  title: string
  url: string
  openBlockers: number
  // blocking is how many open Issues wait for this one.
  blocking: number
  // ready is true when the Issue can be done now.
  ready: boolean
  pause?: boolean
  pending?: boolean
}

export interface ManualList {
  // issues keep the Worker's order, which lists the ready ones first.
  issues: ManualIssue[]
  // complete is false when the Issues were not read, or more may exist than
  // were read.
  complete: boolean
}

export function manualOf(result: Rec, words: CardText = englishText): { manual?: ManualList; notes: string[] } {
  const found = result.manualIssues
  const error = result.manualIssuesError as ApiError | null | undefined
  const truncated = result.manualIssuesTruncated === true
  if (found === undefined && !error && !truncated) return { notes: [] }
  const unread = !!error || (found !== undefined && !Array.isArray(found))
  const notes = [
    ...(unread ? [words.t('note.manualUnread', { error: error ? errorWords(error) : words.t('op.unknown') })] : []),
    ...(truncated ? [words.t('note.manualTruncated')] : []),
  ]
  return { manual: { issues: unread ? [] : list<ManualIssue>(found), complete: !unread && !truncated }, notes }
}
