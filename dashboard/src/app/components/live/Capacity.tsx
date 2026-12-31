import { CirclePause, Loader, WifiOff, type LucideIcon } from 'lucide-react'

import { tones, type Tone } from '@/components/issue/tones'
import { Note } from '@/components/shell/note'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

import type { LiveRunners, RunnerJob } from '@/worker/messages'
import { capacityCounts, runnerCards, type RunnerCard, type RunnerState } from '@/app/lib/runners'

const looks: Record<RunnerState, { tone: Tone; icon: LucideIcon; label: string; text: string }> = {
  busy: { tone: 'info', icon: Loader, label: 'Busy', text: 'Working on an Issue.' },
  idle: { tone: 'neutral', icon: CirclePause, label: 'Idle', text: 'Waiting for a job.' },
}

// Dot is the job's activity mark: a pulsing ring while busy, a still
// hollow dot while idle. It is decorative; the badge beside it carries the
// state as text.
function Dot({ state }: { state: RunnerState }) {
  if (state === 'busy') {
    return (
      <span aria-hidden="true" className="relative flex size-3 shrink-0">
        <span className="absolute inline-flex size-full rounded-full bg-primary opacity-75 motion-safe:animate-ping" />
        <span className="relative inline-flex size-3 rounded-full bg-primary" />
      </span>
    )
  }
  return <span aria-hidden="true" className="size-3 shrink-0 rounded-full border-2 border-muted-foreground" />
}

// Job is what a busy card works on. Every value, the untrusted Issue
// title among them, is plain text and wraps inside the card in full.
function Job({ job }: { job: RunnerJob }) {
  return (
    <div className="flex min-w-0 flex-col gap-2 text-sm wrap-anywhere" data-slot="runner-job">
      <p className="m-0 font-mono text-xs text-muted-foreground" data-slot="job-issue">
        {job.repo}#{job.issue}
      </p>
      {job.title !== undefined && (
        <p className="m-0 font-medium" data-slot="job-title">
          {job.title}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="outline" className={cn(tones.neutral, 'h-auto max-w-full whitespace-normal')} data-slot="job-stage">
          Stage: {job.stage}
        </Badge>
        <span className="text-xs text-muted-foreground" data-slot="job-provider">
          ({job.provider})
        </span>
      </div>
    </div>
  )
}

function Card({ card }: { card: RunnerCard }) {
  const look = looks[card.state]
  const Icon = look.icon
  const busy = card.state === 'busy'
  return (
    <li
      data-slot="runner-card"
      data-runner-state={card.state}
      className={cn('flex min-w-0 flex-col gap-3 overflow-hidden rounded-lg border p-4', busy ? 'border-border bg-card text-card-foreground' : 'border-border-subtle bg-background')}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="flex items-center gap-2 font-medium">
          <Dot state={card.state} />
          {card.label}
        </span>
        <Badge variant="outline" className={tones[look.tone]} data-slot="runner-state">
          <Icon aria-hidden="true" />
          {look.label}
        </Badge>
      </div>
      {busy && (
        <div aria-hidden="true" className="h-1 w-full overflow-hidden rounded-full bg-muted" data-slot="flow">
          <div className="h-full w-full bg-[linear-gradient(90deg,transparent,var(--nf-accent),transparent)] bg-size-[50%_100%] bg-center bg-no-repeat motion-safe:animate-flow" />
        </div>
      )}
      {card.job ? (
        <Job job={card.job} />
      ) : (
        <p className="m-0 text-sm text-muted-foreground" data-slot="runner-text">
          {look.text}
          {card.provider && <span className="text-xs"> ({card.provider})</span>}
        </p>
      )}
    </li>
  )
}

// Capacity shows one card per concurrent job of the Owner's online
// stations, busy or idle, with the counts, the stations not connected and the
// queue. A busy card shows its repository, Issue and stage when the data has
// them. Station names are never shown: the data has none. With no card, the
// section says either that no station is online, or that an online station has
// no free place for the shown repositories: a station also works on other
// repositories. While updating, the old content is not shown but keeps its
// room, so nothing below it moves.
export function Capacity({ runners, updating = false }: { runners?: LiveRunners; updating?: boolean }) {
  if (!runners) return <p className="m-0 text-sm text-muted-foreground">Waiting for live data…</p>
  const cards = runnerCards(runners)
  const counts = capacityCounts(runners, cards)
  const parts = [`${counts.total} ${counts.total === 1 ? 'job' : 'jobs'}`, `${counts.busy} busy`, `${counts.idle} idle`]
  return (
    <div className="grid grid-cols-1" data-slot="capacity">
      <div className={cn('col-start-1 row-start-1 flex min-w-0 flex-col gap-3', updating && 'invisible')} aria-hidden={updating || undefined}>
        <div className="flex flex-col gap-1">
          <p className="m-0 text-sm font-medium" data-slot="capacity-counts">
            {parts.join(' · ')}
          </p>
          <p className="m-0 text-sm text-muted-foreground">More concurrent jobs work more Issues in parallel.</p>
          <p className="m-0 text-sm text-muted-foreground">The number of jobs can change, because the station also works on other repositories.</p>
          <p className="m-0 text-sm text-muted-foreground" data-slot="queue">
            {runners.queued} queued · {runners.running} running
          </p>
        </div>
        {runners.error && (
          <Note tone="warning" data-note="runners-error">
            The station capacity could not be read: {runners.error.code}: {runners.error.message}
          </Note>
        )}
        {counts.offlineHosts > 0 && (
          <p className="m-0 flex items-center gap-2 text-sm text-muted-foreground" data-slot="offline-hosts">
            <WifiOff aria-hidden="true" className="size-4 shrink-0" />
            {counts.offlineHosts} {counts.offlineHosts === 1 ? 'station is' : 'stations are'} offline; their jobs are not counted.
          </p>
        )}
        {cards.length === 0 ? (
          <p className="m-0 rounded-md border border-dashed border-border-subtle px-4 py-6 text-center text-sm text-muted-foreground" data-empty="runners">
            {runners.online > 0
              ? 'A station is online, but it has no free place for these repositories right now, for example because it is busy with other work.'
              : 'No station is online.'}
          </p>
        ) : (
          <ul className="m-0 grid list-none grid-cols-1 gap-3 p-0 sm:grid-cols-2 xl:grid-cols-3">
            {cards.map((c) => (
              <Card key={c.key} card={c} />
            ))}
          </ul>
        )}
      </div>
      {updating && (
        <p className="col-start-1 row-start-1 m-0 text-sm text-muted-foreground" data-slot="capacity-waiting">
          Waiting for the current data…
        </p>
      )}
    </div>
  )
}
