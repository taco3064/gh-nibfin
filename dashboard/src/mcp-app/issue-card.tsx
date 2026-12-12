// The Issue card (Proposal R14.20): one Issue's title and link, stage, open
// blockers and newest and running jobs, and for a waiting choice the answer
// when the user may give it. An Issue Nibfin repairs itself or one that needs
// the user's action is only shown; handling it is left to the conversation
// (Proposal R9.52, R9.55).

import { useEffect, useRef } from 'react'
import { ArrowLeft, CircleCheck, CirclePause, CircleStop, CircleX, Clock, LoaderCircle, type LucideIcon } from 'lucide-react'

import { ExternalMark } from '@/components/issue/external-mark'
import { NeedsPerson } from '@/components/issue/needs-person'
import { AdviceBody, OptionList, RepairBadge, RepairSummary } from '@/components/issue/repair-dialog'
import { RepairAnswer } from '@/components/issue/repair-inline'
import { RunBars, RunLegend } from '@/components/issue/run-strip'
import { StageTrack } from '@/components/issue/stage-track'
import { tones, type Tone } from '@/components/issue/tones'
import { useRepairTarget } from '@/components/issue/use-repair-target'
import { Note } from '@/components/shell/note'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { blockersView, recentRuns, safeLink, stageOf } from '@/lib/issue'
import { issueClosedWords, stoppedByClose, waitingWords } from '@/lib/nibfin'
import type { IssueJob, StatusIssue } from '@/lib/status'
import { cn, formatTime } from '@/lib/utils'

import type { CardIssue } from './cards'

function Blockers({ issue, complete }: { issue: StatusIssue; complete: boolean }) {
  const v = blockersView(issue)
  const count = complete ? String(v.open.length) : `at least ${v.open.length}`
  return (
    <p data-slot="blockers" className="text-sm break-words">
      <span className="text-muted-foreground">Open blockers: </span>
      {v.failed ? (
        <span className="text-danger">{`could not be read: ${v.failed.code}: ${v.failed.message}`}</span>
      ) : v.notRead ? (
        <span className="text-warning">not read</span>
      ) : (
        <span className="font-semibold tabular-nums">{count}</span>
      )}
    </p>
  )
}

interface JobLine {
  stage: string
  words: string
  tone: Tone
  icon: LucideIcon
}

// finishedJobs are the Issue's finished jobs, newest first.
function finishedJobs(issue: StatusIssue): IssueJob[] {
  const time = (j: IssueJob) => Date.parse(j.endedAt ?? j.startedAt ?? '') || 0
  return (issue.jobs ?? []).filter((j) => j.state === 'done').sort((a, b) => time(b) - time(a))
}

// finishedLook is how a finished job reads: succeeded, the neutral stop of a
// closed Issue, or failed with its code.
function finishedLook(result: string | undefined): Pick<JobLine, 'words' | 'tone' | 'icon'> {
  if (result === 'success') return { words: 'Succeeded', tone: 'success', icon: CircleCheck }
  if (stoppedByClose(result)) return { words: issueClosedWords, tone: 'neutral', icon: CircleStop }
  return { words: `Failed${result ? `: ${result}` : ''}`, tone: 'danger', icon: CircleX }
}

// jobLines are the running and queued jobs and the newest finished one.
function jobLines(item: CardIssue): JobLine[] {
  const lines: JobLine[] = item.live.map((j) => {
    const on = j.host ? ` on ${j.host}` : ''
    return j.state === 'running'
      ? { stage: j.stage, words: `Running${on}`, tone: 'info', icon: LoaderCircle }
      : { stage: j.stage, words: `Queued${j.waiting ? `: ${waitingWords(j.waiting)}` : ''}${on}`, tone: 'neutral', icon: Clock }
  })
  const last = finishedJobs(item.issue)[0]
  if (last) {
    const look = finishedLook(last.result)
    const words = [
      look.words,
      last.host ? `on ${last.host}` : '',
      last.endedAt ? `at ${formatTime(last.endedAt)}` : '',
    ]
    lines.push({ ...look, stage: last.stage, words: words.filter(Boolean).join(' ') })
  }
  return lines
}

function Jobs({ item }: { item: CardIssue }) {
  const { issue } = item
  const lines = jobLines(item)
  // The bars are the finished and the running jobs; a queued job has not run.
  const running: IssueJob[] = item.live
    .filter((j) => j.state === 'running')
    .map((j) => ({ stage: j.stage, state: 'running', ...(j.host ? { host: j.host } : {}) }))
  const runs = recentRuns({ ...issue, jobs: [...finishedJobs(issue), ...running] }, 20, item.repo)
  const read = issue.jobs && !issue.jobsError
  return (
    <section aria-label="Jobs" data-slot="jobs" className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h3 className="text-sm font-semibold">Jobs</h3>
        {runs.length > 0 && <RunBars number={issue.number} runs={runs} />}
      </div>
      {runs.length > 0 && <RunLegend />}
      {issue.jobsError && <p className="text-sm break-words text-danger">{`Jobs could not be read in full: ${issue.jobsError.code}: ${issue.jobsError.message}`}</p>}
      {!issue.jobsError && !issue.jobs && <p className="text-sm text-warning">Finished jobs were not read.</p>}
      {lines.length > 0 ? (
        <ul className="m-0 flex list-none flex-col gap-1.5 p-0 text-sm">
          {lines.map(({ stage, words, tone, icon: Icon }, i) => (
            <li key={i} data-slot="job" className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span className="font-medium">{stage}</span>
              <Badge variant="outline" className={cn(tones[tone], 'max-w-full shrink whitespace-normal')}>
                <Icon aria-hidden="true" />
                {words}
              </Badge>
            </li>
          ))}
        </ul>
      ) : (
        read && <p className="text-sm text-muted-foreground">No running or recent jobs.</p>
      )}
    </section>
  )
}

export interface AnswerState {
  // answered is true from the moment an answer was sent until the Issue was
  // read again; readFailed says that reading it failed.
  answered: boolean
  readFailed: boolean
  onFinished: () => void
  onApplying: (applying: boolean) => void
}

// Choice is a waiting choice: its answer, or its options as text with why
// they cannot be answered.
function Choice({ issue, answer }: { issue: StatusIssue; answer: AnswerState }) {
  const repair = issue.repair!
  const target = useRepairTarget(repair, true)
  if (answer.answered) {
    return (
      <>
        <RepairSummary issue={issue} repair={repair} />
        <Note tone={answer.readFailed ? 'warning' : 'info'} data-note="answered">
          {answer.readFailed
            ? 'An answer was sent, but the Issue could not be read again. Use Refresh before answering again.'
            : 'An answer was sent. Reading the Issue again…'}
        </Note>
      </>
    )
  }
  if (target.ready && target.command && target.recommended !== undefined) {
    return (
      <RepairAnswer
        // A refresh that returns the same record keeps a reply being typed.
        key={JSON.stringify([repair.record, repair.job, repair.options])}
        issue={issue}
        repair={repair}
        command={target.command}
        recommended={target.recommended}
        onFinished={answer.onFinished}
        onApplying={answer.onApplying}
      />
    )
  }
  return (
    <>
      <RepairSummary issue={issue} repair={repair} />
      {!target.ready && <OptionList options={repair.options ?? []} reason={target.reason} />}
    </>
  )
}

// Pending is what a pending Issue waits on.
function Pending({ issue, answer }: { issue: StatusIssue; answer: AnswerState }) {
  const { repair } = issue
  if (!repair) {
    const error = issue.pendingCommentError
    const comment = safeLink(issue.pendingComment)
    return (
      <Note tone="warning" data-note="repair-not-read">
        Why this Issue is pending was not read{error ? `: ${error.code}: ${error.message}` : '.'}{' '}
        {comment && (
          <a href={comment} target="_blank" rel="noreferrer" className="text-link underline-offset-4 hover:underline">
            Pending comment <ExternalMark label="(opens in a new tab)" />
          </a>
        )}
      </Note>
    )
  }
  if (repair.state === 'choose') return <Choice issue={issue} answer={answer} />
  return (
    <>
      <RepairSummary issue={issue} repair={repair} />
      {repair.state === 'act' && (
        <div className="flex flex-col gap-3 text-sm">
          <AdviceBody repair={repair} />
          <p data-slot="continue-note" className="rounded-md border border-border-subtle px-3 py-2 text-muted-foreground">
            Nothing here runs from this card. When you have done this, continue in the conversation.
          </p>
        </div>
      )}
    </>
  )
}

export function IssueCard({ item, onBack, backDisabled, answer }: { item: CardIssue; onBack: () => void; backDisabled: boolean; answer: AnswerState }) {
  const { issue, repo } = item
  const url = safeLink(issue.url)
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    heading.current?.focus()
  }, [])
  const title = (
    <>
      <span className="text-muted-foreground tabular-nums">{`#${issue.number}`}</span> {issue.title}
    </>
  )
  return (
    <section data-card="issue" data-issue={issue.url} className="flex min-w-0 flex-col gap-3">
      <Button variant="outline" size="sm" className="w-fit" onClick={onBack} disabled={backDisabled} data-action="back">
        <ArrowLeft aria-hidden="true" />
        Back
      </Button>
      <div className="flex flex-col gap-1">
        <h2 ref={heading} tabIndex={-1} className="text-base leading-snug font-semibold break-words">
          {url ? (
            <a href={url} target="_blank" rel="noreferrer" className="rounded-sm text-foreground underline-offset-4 hover:underline">
              {title} <ExternalMark label="(opens on GitHub in a new tab)" />
            </a>
          ) : (
            title
          )}
        </h2>
        <p className="text-xs break-all text-muted-foreground">{repo}</p>
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <StageTrack stage={stageOf(issue.labels)} />
        {issue.pause && (
          <Badge variant="outline" data-badge="paused" className={tones.warning}>
            <CirclePause aria-hidden="true" />
            Paused
          </Badge>
        )}
        {issue.pending && issue.repair && <RepairBadge repair={issue.repair} />}
      </div>
      <Blockers issue={issue} complete={item.blockersComplete} />
      <Jobs item={item} />
      {issue.pending ? <Pending issue={issue} answer={answer} /> : issue.needsPerson && <NeedsPerson data={issue.needsPerson} />}
    </section>
  )
}
