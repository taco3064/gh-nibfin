// The status card (Proposal R14.19): the numbers the opening tool returned
// and, for yourself or one repository, the Issues that need you, or for the
// stations their running and queued jobs.

import { useEffect, useRef } from 'react'
import { ChevronRight, CircleCheck, CircleDashed, PencilRuler, Rocket } from 'lucide-react'

import { tones } from '@/components/issue/tones'
import { StackedBar } from '@/components/person/stacked-bar'
import { Badge } from '@/components/ui/badge'
import { waitingWords } from '@/lib/nibfin'
import type { WorkerJob } from '@/lib/status'

import { maxRows, needLabels, type CardData, type CardScope } from './cards'

export function scopeTitle(scope: CardScope): string {
  if (scope.kind === 'repo') return scope.repo
  if (scope.kind === 'hosts') return scope.owner ? `Stations of ${scope.owner}` : 'Stations'
  return scope.kind === 'person' && scope.user ? `Your Issues (${scope.user})` : 'Your Issues'
}

function Figure({ term, value, slot }: { term: string; value: string; slot: string }) {
  return (
    <div data-figure={slot} className="flex min-w-0 flex-col rounded-md border border-border-subtle bg-muted/40 px-3 py-1.5">
      <dt className="text-xs text-muted-foreground">{term}</dt>
      <dd className="m-0 text-lg font-semibold break-words tabular-nums">{value}</dd>
    </div>
  )
}

function Numbers({ data }: { data: CardData }) {
  const { stages, stations, queued } = data
  return (
    <>
      {(stages || stations || queued !== undefined) && (
        <dl className="m-0 grid grid-cols-[repeat(auto-fit,minmax(7rem,1fr))] gap-2">
          {stages && <Figure slot="open" term="Open Issues" value={String(stages.open)} />}
          {stations && <Figure slot="stations" term="Station jobs busy" value={`${stations.busy} of ${stations.total}`} />}
          {queued !== undefined && <Figure slot="queued" term="Queued jobs" value={String(queued)} />}
        </dl>
      )}
      {stages && (
        <StackedBar
          label="Open Issues by stage"
          segments={[
            { key: 'shape', label: 'Shape', count: stages.shape, className: 'bg-info', icon: PencilRuler },
            { key: 'deliver', label: 'Deliver', count: stages.deliver, className: 'bg-primary', icon: Rocket },
            ...(stages.done > 0 ? [{ key: 'done', label: 'Done', count: stages.done, className: 'bg-success', icon: CircleCheck }] : []),
            ...(stages.other > 0 ? [{ key: 'other', label: 'Other', count: stages.other, className: 'bg-muted-foreground', icon: CircleDashed }] : []),
          ]}
        />
      )}
    </>
  )
}

const rowClass =
  'flex w-full min-w-0 cursor-pointer items-center gap-2 rounded-md border border-border-subtle px-3 py-2 text-left hover:bg-accent'

function IssueRows({ data, onOpen, focus }: { data: CardData; onOpen: (url: string) => void; focus?: string }) {
  const rows = data.needs.slice(0, maxRows)
  const more = data.needs.length - rows.length
  const returned = useRef<HTMLButtonElement>(null)
  // Back from an Issue card returns the focus to its row.
  useEffect(() => {
    returned.current?.focus()
  }, [])
  if (rows.length === 0) {
    return (
      <p data-slot="no-needs" className="text-sm text-muted-foreground">
        {data.complete ? 'No Issue needs you.' : 'No Issue that was read needs you.'}
      </p>
    )
  }
  return (
    <section aria-label="Needs you" data-slot="needs" className="flex flex-col gap-2">
      <h3 className="text-sm font-semibold">{`Needs you (${data.needs.length})`}</h3>
      <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
        {rows.map((r) => (
          <li key={r.issue.url}>
            <button
              type="button"
              ref={r.issue.url === focus ? returned : undefined}
              data-open-issue={r.issue.url}
              className={rowClass}
              onClick={() => onOpen(r.issue.url)}
            >
              <span className="flex min-w-0 flex-1 flex-col gap-1">
                <span className="text-sm font-medium break-words">
                  <span className="text-muted-foreground tabular-nums">{`#${r.issue.number}`}</span> {r.issue.title}
                </span>
                <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <Badge variant="outline" data-need={r.need} className={r.need === 'failed' ? tones.danger : tones.warning}>
                    {needLabels[r.need!]}
                  </Badge>
                  {data.scope.kind === 'person' && <span className="text-xs break-all text-muted-foreground">{r.repo}</span>}
                </span>
              </span>
              <ChevronRight aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
            </button>
          </li>
        ))}
      </ul>
      {more > 0 && (
        <p data-slot="more" className="text-sm text-muted-foreground">
          {`${more} more. Ask in the conversation to see them.`}
        </p>
      )}
    </section>
  )
}

function jobLine(j: WorkerJob): string {
  if (j.state === 'running') return j.host ? `Running on ${j.host}` : 'Running'
  return j.waiting ? `Queued: ${waitingWords(j.waiting)}` : 'Queued'
}

function JobRows({ jobs }: { jobs: WorkerJob[] }) {
  const rows = jobs.slice(0, maxRows)
  const more = jobs.length - rows.length
  if (rows.length === 0) {
    return (
      <p data-slot="no-jobs" className="text-sm text-muted-foreground">
        No running or queued jobs.
      </p>
    )
  }
  return (
    <section aria-label="Jobs" data-slot="jobs" className="flex flex-col gap-2">
      <h3 className="text-sm font-semibold">{`Running and queued jobs (${jobs.length})`}</h3>
      <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
        {rows.map((j, i) => (
          <li key={i} data-job={j.state} className="flex min-w-0 flex-col gap-1 rounded-md border border-border-subtle px-3 py-2 text-sm">
            <span className="font-medium break-all">{`${j.repo}${j.issue === undefined ? '' : `#${j.issue}`} · ${j.stage}`}</span>
            <span className="flex">
              <Badge variant="outline" className={`${j.state === 'running' ? tones.info : tones.neutral} whitespace-normal`}>
                {jobLine(j)}
              </Badge>
            </span>
          </li>
        ))}
      </ul>
      {more > 0 && <p data-slot="more" className="text-sm text-muted-foreground">{`${more} more.`}</p>}
    </section>
  )
}

export function StatusCard({ data, onOpen, focus }: { data: CardData; onOpen: (url: string) => void; focus?: string }) {
  const { scope } = data
  // When no Issue was read, the notes say why; an empty list would not.
  const listIssues = data.complete || data.issues.length > 0
  return (
    <section data-card="status" data-scope={scope.kind} className="flex flex-col gap-3">
      <h2 className="text-base font-semibold break-words">{scopeTitle(scope)}</h2>
      <Numbers data={data} />
      {scope.kind === 'hosts' ? data.jobs && <JobRows jobs={data.jobs} /> : listIssues && <IssueRows data={data} onOpen={onOpen} focus={focus} />}
    </section>
  )
}
