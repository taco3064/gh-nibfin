import { useRef, useState, type ReactNode } from 'react'
import { Check, CircleHelp, Copy, FileText, Hand, Info, ListChecks, Wrench } from 'lucide-react'

import { OperationDialog } from '@/components/operation'
import { ErrorText, type FieldInputs } from '@/components/operation/operation-fields'
import { JobLogDialog } from '@/components/runner/job-log-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Textarea } from '@/components/ui/textarea'
import type { IssueRef } from '@/lib/data-source'
import { latestRun, repairLook, safeLink, type Access, type RepairLook } from '@/lib/issue'
import { fieldIds } from '@/lib/operation'
import type { Repair, RepairOption, StatusIssue } from '@/lib/status'
import { cn } from '@/lib/utils'

import { ExternalMark } from './external-mark'
import { NeedsPerson } from './needs-person'
import { pickOption, repairLabels, replying, typeReply } from './repair-reply'
import { tones } from './tones'
import { issuesKey, optionKey, replyKey, type RepairTarget } from './use-repair-target'

const linkClass = 'rounded-sm text-link underline-offset-4 hover:underline'

// SafeLink is a link that opens in a new tab, only for an http(s) URL;
// any other value is shown as text.
function SafeLink({ href, children, label }: { href: string | undefined; children: ReactNode; label: string }) {
  const url = safeLink(href)
  if (!url) return <span className="break-all text-muted-foreground">{href}</span>
  return (
    <a href={url} target="_blank" rel="noreferrer noopener" className={cn(linkClass, 'break-words')}>
      {children} <ExternalMark label={label} />
    </a>
  )
}

const repairIcons: Record<RepairLook['state'], typeof Wrench> = {
  repairing: Wrench,
  choose: ListChecks,
  act: Hand,
  unknown: CircleHelp,
}

// RepairBadge is the repair state of a pending Issue (Proposal R9.52), an
// icon with its label.
export function RepairBadge({ repair }: { repair: Repair }) {
  const look = repairLook(repair)
  const Icon = repairIcons[look.state]
  return (
    <Badge variant="outline" data-repair={look.state} className={cn(tones[look.tone], 'whitespace-normal')}>
      <Icon aria-hidden="true" />
      {look.label}
    </Badge>
  )
}

function Fact({ term, children, slot }: { term: string; children: ReactNode; slot: string }) {
  return (
    <div data-slot={slot} className="flex flex-col gap-0.5 sm:grid sm:grid-cols-[8rem_1fr] sm:gap-3">
      <dt className="text-muted-foreground">{term}</dt>
      <dd className="min-w-0 break-words whitespace-pre-line">{children}</dd>
    </div>
  )
}

// issueRef is the Issue as the run-log route names it: HOST/OWNER/REPO from
// the Issue URL, and its number; undefined when the URL is not an Issue URL.
function issueRef(issue: StatusIssue): IssueRef | undefined {
  try {
    const u = new URL(issue.url)
    const [owner, repo, kind] = u.pathname.split('/').filter(Boolean)
    return owner && repo && kind === 'issues' ? { repo: `${u.hostname}/${owner}/${repo}`, number: issue.number } : undefined
  } catch {
    return undefined
  }
}

// RunRecord is the run record of the job behind the pending (Proposal R9.53,
// R4.59): a button that opens the log kept on this host, never a link to
// GitHub Actions. Without a job id it says none was named.
function RunRecord({ issue, job }: { issue: StatusIssue; job: string | undefined }) {
  const ref = issueRef(issue)
  if (!job || !ref) return <span className="text-muted-foreground" data-slot="run-record-none">No run record named</span>
  return (
    <JobLogDialog
      id={job}
      issue={ref}
      title={`Run record of #${issue.number}`}
      trigger={(
        <button type="button" data-action="open-run-log" className={cn(linkClass, 'text-left break-words')}>
          <FileText aria-hidden="true" className="mr-1 inline size-3.5" />
          <span>{`Run log · job ${job.slice(0, 8)}`}</span>
          <span className="sr-only">{job.slice(8)}</span>
        </button>
      )}
    />
  )
}

// RepairSummary is the head of the Repair dialog (Proposal R9.53): the
// state, the category, the reason, what Nibfin did, and links to the
// repair record, the pending comment and the latest run, then what an
// earlier decision left for a person, when Core reports any. All of it is
// the record's and Core's text, shown only as text.
export function RepairSummary({ issue, repair }: { issue: StatusIssue; repair: Repair }) {
  const run = latestRun(issue)
  return (
    <section aria-label="Why it stopped" data-slot="repair-summary" className="flex flex-col gap-3 rounded-md border border-border-subtle bg-muted/40 p-3 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <RepairBadge repair={repair} />
        {repair.category && (
          <span data-slot="repair-category" className="break-words text-muted-foreground">
            {repair.category}
          </span>
        )}
      </div>
      <p data-slot="repair-reason" className="font-medium break-words">
        {repair.reason}
      </p>
      <dl className="flex flex-col gap-2">
        {repair.done && (
          <Fact term="Nibfin did" slot="repair-done">
            {repair.done}
          </Fact>
        )}
        <Fact term="Links" slot="repair-links">
          <span className="flex flex-wrap gap-x-4 gap-y-1">
            {repair.record ? (
              <SafeLink href={repair.record} label="(opens in a new tab)">
                Repair record
              </SafeLink>
            ) : (
              <span className="text-muted-foreground">No repair record</span>
            )}
            {issue.pendingComment && (
              <SafeLink href={issue.pendingComment} label="(opens in a new tab)">
                Pending comment
              </SafeLink>
            )}
            <RunRecord issue={issue} job={repair.job} />
            {run.kind === 'run' && (
              <SafeLink href={run.run.url} label="(opens in a new tab)">
                Latest run
              </SafeLink>
            )}
            {run.kind === 'failed' && (
              <span className="text-danger">{`Runs could not be read: ${run.error.code}: ${run.error.message}`}</span>
            )}
            {run.kind === 'notRead' && <span className="text-muted-foreground">Runs not read</span>}
            {run.kind === 'none' && <span className="text-muted-foreground">No runs</span>}
          </span>
        </Fact>
      </dl>
      {issue.needsPerson && <NeedsPerson data={issue.needsPerson} className="bg-card" />}
    </section>
  )
}

// boundaryNote is on every option card: choosing an option lets Nibfin
// change only the Issue text and Blocked by (Proposal R4.51); whatever else
// the option needs is the person's to do.
export const boundaryNote =
  'Choosing this lets Nibfin change only the Issue text and Blocked by. Any step beyond that, such as adding a label, running CI, closing the Issue or opening a PR, is yours to do.'

// OptionText is what one option card says: the option, how Nibfin changes the
// Issue, what happens next and what stays the person's to do.
function OptionText({ option: o, id }: { option: RepairOption; id?: string }) {
  return (
    <span className="flex min-w-0 flex-col gap-2">
      <span className="flex flex-wrap items-center gap-x-2 gap-y-1 font-medium break-words">
        <span className="tabular-nums">{`${o.number}.`}</span>
        <span className="min-w-0 break-words">{o.title}</span>
        {o.recommended && (
          <Badge variant="outline" className={tones.success} data-slot="recommended">
            Recommended
          </Badge>
        )}
      </span>
      <span id={id} className="flex flex-col gap-2">
        {o.issueChange && (
          <span data-slot="issue-change" className="break-words whitespace-pre-line">
            <span className="text-muted-foreground">Nibfin changes the Issue: </span>
            {o.issueChange}
          </span>
        )}
        {o.consequence && (
          <span data-slot="consequence" className="flex flex-col gap-0.5">
            <span className="text-xs font-medium text-muted-foreground">What happens next</span>
            <span className="break-words whitespace-pre-line">{o.consequence}</span>
          </span>
        )}
        <span data-slot="boundary" className="flex items-start gap-1.5 text-xs break-words text-muted-foreground">
          <Info aria-hidden="true" className="mt-px size-3.5 shrink-0" />
          <span>{boundaryNote}</span>
        </span>
      </span>
    </span>
  )
}

// optionInputs shows the Issue as fixed text, the record's options as
// suggestion cards, a reply in the person's own words beside them, and no
// repository field: the Issue URL carries it. Exactly one of the option and
// the reply is sent (repair-reply.ts); last is the option picked last,
// which a blank reply brings back.
export function optionInputs(issue: StatusIssue, repair: Repair, last: string, setLast: (v: string) => void): FieldInputs {
  const options = repair.options ?? []
  return ({ field, value, error, disabled, onChange, values, set }) => {
    if (field.key === issuesKey) {
      return (
        <p data-field={field.key} className="text-sm break-words">
          <span className="text-muted-foreground">Issue </span>
          <span className="font-medium">{`#${issue.number} ${issue.title}`}</span>
        </p>
      )
    }
    if (field.key === optionKey) {
      const i = fieldIds(field.key)
      const pick = (v: string) => {
        setLast(v)
        for (const [k, nv] of Object.entries(pickOption(v))) set(k, nv)
      }
      return (
        <fieldset data-field={field.key} className="flex min-w-0 flex-col gap-2" aria-describedby={error ? i.error : undefined}>
          <legend id={i.label} className="mb-1 text-sm font-medium">
            Suggested options
          </legend>
          <p className="mb-1 text-sm break-words text-muted-foreground">Pick one, or reply in your own words below.</p>
          <RadioGroup
            value={String(value)}
            onValueChange={pick}
            disabled={disabled}
            aria-labelledby={i.label}
            aria-invalid={error ? true : undefined}
            className="gap-2"
          >
            {options.map((o) => {
              const id = `${i.input}-${o.number}`
              return (
                <label
                  key={o.number}
                  htmlFor={id}
                  data-option={o.number}
                  className="flex cursor-pointer items-start gap-3 rounded-md border border-border p-3 text-sm has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-accent has-[:disabled]:cursor-not-allowed"
                >
                  <RadioGroupItem id={id} value={String(o.number)} className="mt-0.5" aria-describedby={`${id}-more`} />
                  <OptionText option={o} id={`${id}-more`} />
                </label>
              )
            })}
          </RadioGroup>
          <ErrorText id={i.error} text={error} />
        </fieldset>
      )
    }
    if (field.key === replyKey) {
      const i = fieldIds(field.key)
      const text = String(value)
      const on = replying(values)
      return (
        <div data-field={field.key} data-replying={on ? 'true' : 'false'} className="flex min-w-0 flex-col gap-2">
          <div className="flex items-center gap-3 text-xs text-muted-foreground" aria-hidden="true">
            <span className="h-px flex-1 bg-border" />
            or
            <span className="h-px flex-1 bg-border" />
          </div>
          <label id={i.label} htmlFor={i.input} className="text-sm font-medium">
            Reply in your own words
          </label>
          <Textarea
            id={i.input}
            value={text}
            disabled={disabled}
            rows={3}
            aria-invalid={error ? true : undefined}
            aria-describedby={[i.help, error ? i.error : ''].filter(Boolean).join(' ')}
            placeholder="For example: keep option 2, but leave the old attachments for a later Issue."
            className="max-h-64"
            onChange={(e) => {
              const r = typeReply(e.target.value, values, last)
              setLast(r.last)
              onChange(e.target.value)
              for (const [k, nv] of Object.entries(r.changes)) if (k !== replyKey) set(k, nv)
            }}
          />
          <p id={i.help} className="text-sm break-words text-muted-foreground">
            {on
              ? 'Your reply is sent instead of an option, as one comment posted exactly as written. You see the comment before it is sent.'
              : 'Posted as written, as one comment on the Issue; Nibfin’s next Shape run reads it. Leave it empty to send the picked option.'}
          </p>
          <ErrorText id={i.error} text={error} />
        </div>
      )
    }
    // The Issue URL carries the repository.
    if (field.key === 'repo') return null
    return undefined
  }
}

// CopyBlock shows a command or text as code with a Copy button; nothing
// runs from it (Proposal R9.55).
function CopyBlock({ text, label }: { text: string; label: string }) {
  const [copy, setCopy] = useState<'idle' | 'copied' | 'failed'>('idle')
  const onCopy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setCopy('copied')
    } catch {
      setCopy('failed')
    }
  }
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <pre className="max-h-64 overflow-auto rounded-md border border-border-subtle bg-muted p-3 text-xs break-words whitespace-pre-wrap">
        <code>{text}</code>
      </pre>
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" size="sm" onClick={() => void onCopy()} data-action="copy" aria-label={`${copy === 'copied' ? 'Copied' : 'Copy'} ${label}`}>
          {copy === 'copied' ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
          {copy === 'copied' ? 'Copied' : 'Copy'}
        </Button>
        <span role="status" className="text-xs text-muted-foreground">
          {copy === 'failed' ? 'Copy failed: select the text' : ''}
        </span>
      </div>
    </div>
  )
}

interface ReadDialogProps {
  issue: StatusIssue
  repair: Repair
  open: boolean
  onOpenChange: (o: boolean) => void
}

// ReadDialog shows a repair record that is only read here: its facts and
// links, then what the caller adds.
function ReadDialog({ issue, repair, open, onOpenChange, children }: ReadDialogProps & { children: ReactNode }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent data-slot="repair-dialog" data-repair={repair.state} className="flex max-h-[calc(100svh-2rem)] flex-col bg-card sm:max-w-2xl">
        <DialogHeader className="pr-8 text-left">
          <DialogTitle className="break-words">{`Repair #${issue.number}`}</DialogTitle>
          <DialogDescription className="break-words">{issue.title}</DialogDescription>
        </DialogHeader>
        <div className="-mx-6 flex min-h-0 flex-col gap-4 overflow-y-auto px-6 py-1 text-sm">
          <RepairSummary issue={issue} repair={repair} />
          {children}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// AdviceBody is what a Needs your action record says to do: its advice, steps
// and bug report. Nothing in it runs or writes anything (Proposal R9.55).
export function AdviceBody({ repair }: { repair: Repair }) {
  const steps = repair.steps ?? []
  const bug = repair.bugReport
  return (
    <>
      {repair.advice && (
        <section aria-label="What to do" data-slot="repair-advice" className="flex flex-col gap-1">
          <h3 className="font-semibold">What to do</h3>
          <p className="break-words whitespace-pre-line">{repair.advice}</p>
        </section>
      )}
      {steps.length > 0 && (
        <section aria-label="Steps" data-slot="repair-steps" className="flex flex-col gap-2">
          <h3 className="font-semibold">Steps</h3>
          <ol className="flex list-decimal flex-col gap-3 pl-5">
            {steps.map((s, i) => (
              <li key={i} className="min-w-0 pl-1">
                <div className="flex min-w-0 flex-col gap-1.5">
                  <p className="break-words whitespace-pre-line">{s.text}</p>
                  {s.link && (
                    <SafeLink href={s.link} label="(opens in a new tab)">
                      <span className="break-all">{s.link}</span>
                    </SafeLink>
                  )}
                  {s.command && <CopyBlock text={s.command} label={`the command of step ${i + 1}`} />}
                </div>
              </li>
            ))}
          </ol>
        </section>
      )}
      {bug && (
        <section aria-label="Bug report" data-slot="repair-bug" className="flex flex-col gap-2">
          <h3 className="font-semibold">Report it to Nibfin</h3>
          <p className="break-words">
            File it at{' '}
            <SafeLink href={bug.url} label="(opens in a new tab)">
              <span className="break-all">{bug.url}</span>
            </SafeLink>
          </p>
          <p className="font-medium break-words">{bug.title}</p>
          <CopyBlock text={bug.body} label="the bug report" />
        </section>
      )}
    </>
  )
}

// AdviceDialog shows that advice. The person resumes afterwards.
function AdviceDialog(props: ReadDialogProps) {
  return (
    <ReadDialog {...props}>
      <AdviceBody repair={props.repair} />
      <p data-slot="repair-resume-note" className="rounded-md border border-border-subtle px-3 py-2 text-muted-foreground">
        Nothing here runs from the Dashboard. When you have done this, use Resume on the Issue to remove pending.
      </p>
    </ReadDialog>
  )
}

// OptionList shows a choose record to a viewer who cannot answer it: its
// options as text, with nothing to pick or send, and why (Proposal R9.56).
export function OptionList({ options, reason }: { options: readonly RepairOption[]; reason: string }) {
  return (
    <>
      <section aria-label="Suggested options" data-slot="repair-options" className="flex flex-col gap-2">
        <h3 className="font-semibold">Suggested options</h3>
        <ul className="flex flex-col gap-2">
          {options.map((o) => (
            <li key={o.number} data-option={o.number} className="flex rounded-md border border-border p-3">
              <OptionText option={o} />
            </li>
          ))}
        </ul>
      </section>
      <p data-slot="repair-read-only" className="rounded-md border border-border-subtle px-3 py-2 text-muted-foreground">
        {reason}
      </p>
    </>
  )
}

// OptionsDialog shows that list for a choose record the viewer cannot answer.
function OptionsDialog({ reason, ...props }: ReadDialogProps & { reason: string }) {
  return (
    <ReadDialog {...props}>
      <OptionList options={props.repair.options ?? []} reason={reason} />
    </ReadDialog>
  )
}

export interface RepairActionProps {
  issue: StatusIssue
  repair: Repair
  gate: Access
  target: RepairTarget
  // describedBy names the elements with the reasons the button is disabled.
  describedBy?: string
  // onChanged asks the placing view to read the status again.
  onChanged: () => void
}

// RepairAction is the Repair button of a pending Issue that waits on a
// person, and its dialog (Proposal R9.53–R9.56). Waiting for your choice
// answers the record with resume --option, sent at once as resume is, or
// with resume --reply in the person's own words, which stops at the preview
// of the exact comment first. Needs your action only shows the advice, and a
// viewer who cannot answer a choice reads it.
export function RepairAction({ issue, repair, gate, target, describedBy, onChanged }: RepairActionProps) {
  const [open, setOpen] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  // last is the option picked last in the open dialog, the recommended one
  // when it opens.
  const [last, setLast] = useState('')
  const choose = repair.state === 'choose'
  const readOnly = !target.ready && target.readOnly === true
  const openable = gate.enabled && (target.ready || readOnly)
  // The dialogs have no trigger element, so closing one moves focus back to
  // the button that opened it.
  const onOpenChange = (o: boolean) => {
    setOpen(o)
    if (!o) requestAnimationFrame(() => button.current?.focus())
  }
  return (
    <>
      <Button
        ref={button}
        variant="outline"
        size="sm"
        data-action="repair"
        disabled={!openable}
        aria-describedby={!openable || readOnly ? describedBy : undefined}
        onClick={() => {
          setLast(target.ready && target.recommended !== undefined ? String(target.recommended) : '')
          setOpen(true)
        }}
      >
        <Wrench aria-hidden="true" />
        Repair
      </Button>
      {choose && target.ready && target.command && target.recommended !== undefined && (
        <OperationDialog
          command={target.command}
          open={open}
          onOpenChange={onOpenChange}
          onFinished={onChanged}
          title={`Repair #${issue.number}`}
          initial={{ [issuesKey]: issue.url, [optionKey]: String(target.recommended), [replyKey]: '' }}
          intro={<RepairSummary issue={issue} repair={repair} />}
          inputs={optionInputs(issue, repair, last, setLast)}
          confirm={replying}
          labels={repairLabels}
        />
      )}
      {readOnly && <OptionsDialog issue={issue} repair={repair} reason={target.reason} open={open} onOpenChange={onOpenChange} />}
      {!choose && <AdviceDialog issue={issue} repair={repair} open={open} onOpenChange={onOpenChange} />}
    </>
  )
}
