import type { ReactNode } from 'react'
import { ArrowUpCircle, Clock, CloudCog, ExternalLink, History, KeyRound, ListChecks, LoaderCircle, LogIn, Minus, Network, Plus, Server, ServerOff, ShieldOff, Ticket, type LucideIcon } from 'lucide-react'

import { IssueItem } from '@/components/issue'
import { Note } from '@/components/shell/note'
import { SectionLoading } from '@/components/shell/section-loading'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import type { Change } from '@/lib/issue'
import { LoadingContext } from '@/lib/loading-context'
import { providerTitle } from '@/lib/login'
import type { Values } from '@/lib/operation'
import { busyLanes, hostWorker, localRunners, recordsNote, runnerCards, verificationSlots, waitingWords, type Lane, type LaneBar, type RunnerCard, type VerificationSlots } from '@/lib/nibfin'
import { clock, elapsed, hourTicks, slotIssueView, type Label, type SlotIssueView } from '@/lib/runner'
import type { HostJob, NibfinHostReport, NibfinReport, PersonView, ProviderReport, WorkerJob, WorkerReport } from '@/lib/status'
import { cn, formatTime } from '@/lib/utils'

import { ErrorText, HostCard, Tag } from './host-card'
import { JobLogDialog } from './job-log-dialog'
import { StateRing } from './state-ring'
import { useNow } from './use-now'
import { useSlotIssue } from './use-slot-issue'

// Opens a command's dialog, as the Station view does: preset is the provider
// to pick, or the initial values of the fields with its keys.
export type Opener = (api: string, preset: string | Values) => void

const stateText: Record<RunnerCard['state'], string> = { idle: 'Idle', busy: 'Busy', offline: 'Offline' }

const linkClass = 'rounded-sm font-medium text-link underline-offset-2 hover:underline'

// WorkerSections is the Station view's body (Proposal R9.5, R9.17): the host
// with this host's nibfin-host, one section per provider with a card per
// slot, the verification slots apart from them, the Workers with their
// connection and queue, and the busy lanes of the last 24 hours from the
// Worker's job records. A host that could not be
// read shows why; no card is invented for it.
export function WorkerSections({ data, open, has }: { data: PersonView; open?: Opener; has: (api: string) => boolean }) {
  const now = useNow()
  const host = data.host
  const n = data.nibfin
  const nh = host.nibfinHost
  const local = localRunners(data)
  const cards = local.kind === 'slots' && nh ? runnerCards(nh) : []
  const verification = local.kind === 'slots' && nh ? verificationSlots(nh) : undefined
  const providers: ProviderReport[] = [...(host.providers ?? [])]
  for (const c of cards) {
    if (!providers.some((p) => p.provider === c.provider)) providers.push({ provider: c.provider, loggedIn: false })
  }
  return (
    <>
      <HostCard host={host}>
        <NibfinHostState n={n} nh={nh} open={has('station-add') ? open : undefined} />
      </HostCard>
      {local.kind === 'unknown' && (
        <Note tone="warning" data-note="host-unknown">
          This host&apos;s nibfin-host could not be read, so its station and jobs are not shown; the host card above says why. The Dashboard
          never starts the machine.
        </Note>
      )}
      {local.kind !== 'unknown' &&
        providers.map((p) => (
          <ProviderSection
            key={p.provider}
            provider={p}
            cards={cards.filter((c) => c.provider === p.provider)}
            installed={local.kind === 'slots'}
            now={now}
            githubHost={data.githubHost}
            open={open}
            has={has}
          />
        ))}
      {verification && <VerificationCard slots={verification} />}
      {(n?.workers ?? []).map((w, i) => (
        <WorkerCard key={w.installation ?? w.url} worker={w} n={n} first={i === 0} open={open} has={has} />
      ))}
      {n?.error && (
        <Note tone="warning" data-note="nibfin-error">
          {n.error.code}: {n.error.message}
        </Note>
      )}
      <BusyLanes n={n} nh={nh} />
      <UpgradeCard open={has('upgrade') ? open : undefined} />
    </>
  )
}

// NibfinHostState is the nibfin-host part of the host card: its service,
// link to the Worker and image, or why it is unknown or absent. An installed
// station can also be connected to an installation it hosts, with that
// installation's registration code, through station add.
export function NibfinHostState({ n, nh, open }: { n?: NibfinReport; nh?: NibfinHostReport; open?: Opener }) {
  if (n?.host === 'unknown') {
    return (
      <div className="flex flex-col gap-1.5" data-slot="nibfin-host">
        <p className="text-sm text-muted-foreground">nibfin-host</p>
        <Tag slot="nibfin-host" label={{ text: 'Unknown', tone: 'warning' }} />
        {n.hostError && <ErrorText error={n.hostError} />}
      </div>
    )
  }
  if (!nh || !nh.installed) {
    return (
      <div className="flex flex-col gap-1.5" data-slot="nibfin-host">
        <p className="text-sm text-muted-foreground">nibfin-host</p>
        <Tag slot="nibfin-host" label={{ text: 'Not on this host', tone: 'neutral' }} />
      </div>
    )
  }
  const link: Label = !nh.link
    ? { text: `Service ${nh.service ?? 'unknown'}`, tone: 'danger' }
    : nh.link.state === 'connected'
      ? { text: 'Connected to the Worker', tone: 'success' }
      : nh.link.state === 'key-refused'
        ? { text: 'Host key refused', tone: 'danger' }
        : { text: 'Connecting to the Worker', tone: 'warning' }
  return (
    <div className="flex flex-col gap-1.5" data-slot="nibfin-host">
      <p className="text-sm text-muted-foreground">
        nibfin-host {nh.name && <span className="font-medium text-foreground">{nh.name}</span>}
      </p>
      <div className="flex flex-wrap items-center gap-1.5">
        <Tag slot="link" label={link} />
        {nh.link?.since && (
          <span className="text-xs text-muted-foreground">
            since <time dateTime={nh.link.since}>{formatTime(nh.link.since)}</time>
          </span>
        )}
      </div>
      {nh.image && <p className="text-xs break-all text-muted-foreground">Image {nh.image}</p>}
      {nh.error && <ErrorText error={nh.error} />}
      {open && (
        <div className="flex flex-wrap gap-2 pt-1">
          <Button variant="outline" size="sm" onClick={() => open('station-add', {})} data-open="station-add" data-slot="host-installation" className="flex-1 sm:flex-none">
            <Network aria-hidden="true" />
            Host an installation…
          </Button>
        </div>
      )}
    </div>
  )
}

// The station commands of an installation's admin, as its card offers them.
const hostCommands: { api: string; label: string; icon: LucideIcon }[] = [
  { api: 'station-code', label: 'Registration code…', icon: Ticket },
  { api: 'station-list', label: 'Stations…', icon: Server },
  { api: 'station-revoke', label: 'Revoke station…', icon: ShieldOff },
]

// HostCommands are the buttons of the installation's station commands the command
// schema lists. An organization's installation is picked by its login.
export function HostCommands({ worker: w, open, has }: { worker: WorkerReport; open?: Opener; has: (api: string) => boolean }) {
  const listed = hostCommands.filter((c) => has(c.api))
  if (!open || listed.length === 0) return null
  const preset: Values = w.ownerType === 'Organization' && w.owner ? { org: w.owner } : {}
  return (
    <div className="flex w-full flex-wrap gap-2 sm:w-auto" data-slot="host-commands">
      {listed.map(({ api, label, icon: I }) => (
        <Button key={api} variant="outline" size="sm" onClick={() => open(api, preset)} data-open={api} className="flex-1 sm:flex-none">
          <I aria-hidden="true" />
          {label}
        </Button>
      ))}
    </div>
  )
}

function OpenButton({ api, provider, open, has, icon: I, children }: { api: string; provider: string; open?: Opener; has: (api: string) => boolean; icon: LucideIcon; children: ReactNode }) {
  return (
    <Button variant="outline" size="sm" disabled={!open || !has(api)} onClick={() => open?.(api, provider)} data-open={api} className="flex-1 sm:flex-none">
      <I aria-hidden="true" />
      {children}
    </Button>
  )
}

// ProviderSection is one provider's login, its commands and a card per slot.
function ProviderSection({
  provider,
  cards,
  installed,
  now,
  githubHost,
  open,
  has,
}: {
  provider: ProviderReport
  cards: RunnerCard[]
  installed: boolean
  now: number
  githubHost: string
  open?: Opener
  has: (api: string) => boolean
}) {
  const p = provider.provider
  const titleId = `provider-${p}`
  return (
    <Card className="gap-4 border-border-subtle py-4" data-provider={p} aria-labelledby={titleId} role="region">
      <CardHeader className="flex flex-col gap-3 px-4 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between sm:px-6">
        <div className="flex min-w-0 flex-col gap-1.5">
          <CardTitle>
            <h2 id={titleId} className="text-base">
              {providerTitle(p)}
            </h2>
          </CardTitle>
          <div className="flex flex-wrap items-center gap-1.5" data-slot="login-state">
            {provider.error ? (
              <ErrorText error={provider.error} />
            ) : (
              <Tag slot="login" icon={KeyRound} label={provider.loggedIn ? { text: 'Logged in', tone: 'success' } : { text: 'Not logged in', tone: 'warning' }} />
            )}
          </div>
        </div>
        <div className="flex w-full flex-wrap gap-2 sm:w-auto">
          <OpenButton api="login" provider={p} open={open} has={has} icon={LogIn}>
            Log in…
          </OpenButton>
          <OpenButton api="station-add" provider={p} open={open} has={has} icon={Plus}>
            Add jobs…
          </OpenButton>
          <OpenButton api="station-remove" provider={p} open={open} has={has} icon={Minus}>
            Remove jobs…
          </OpenButton>
        </div>
      </CardHeader>
      <CardContent className="px-4 sm:px-6">
        {cards.length === 0 ? (
          <p className="text-sm text-muted-foreground">{installed ? `No ${p} jobs on this station.` : `No ${p} jobs on this machine.`}</p>
        ) : (
          <ul aria-label={`${providerTitle(p)} jobs`} className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {cards.map((c) => (
              <SlotCard key={`${c.provider}-${c.n}`} card={c} now={now} githubHost={githubHost} />
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}

// VerificationCard is the station's verification jobs, which are apart from
// the providers' jobs above: busy of total, a ring per slot and whether the
// host is offline.
function VerificationCard({ slots }: { slots: VerificationSlots }) {
  return (
    <Card className="gap-4 border-border-subtle py-4" data-card="verification" role="region" aria-labelledby="verification-title">
      <CardHeader className="px-4 sm:px-6">
        <CardTitle>
          <h2 id="verification-title" className="flex items-center gap-2 text-base">
            <ListChecks aria-hidden="true" className="size-5 shrink-0" />
            Verification jobs
          </h2>
        </CardTitle>
        <CardDescription>For verification runs only, apart from the providers&apos; agent jobs.</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 px-4 sm:px-6">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <p className="font-heading text-lg font-semibold tabular-nums" data-slot="verification-count">
            {slots.total === 0 ? 'None on this host' : `${slots.busy} busy of ${slots.total}`}
          </p>
          {!slots.online && <Tag slot="verification-state" icon={ServerOff} label={{ text: 'Offline', tone: 'warning' }} />}
        </div>
        {slots.states.length > 0 && (
          <div className="flex flex-wrap gap-2" aria-hidden="true">
            {slots.states.map((state, i) => (
              <StateRing key={i} state={state} />
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  )
}

// issueURL is the GitHub page of a job's Issue; the repository and number
// were checked by status.
function issueURL(repo: string, issue: number): string {
  return `https://github.com/${repo}/issues/${issue}`
}

// IssueLink links a job's Issue on GitHub.
function IssueLink({ repo, issue }: { repo: string; issue: number }) {
  return (
    <a href={issueURL(repo, issue)} target="_blank" rel="noreferrer" className={linkClass}>
      {`${repo}#${issue}`}
      <ExternalLink aria-hidden="true" className="ms-1 inline size-3.5 align-[-0.125em]" />
      <span className="sr-only"> (opens GitHub)</span>
    </a>
  )
}

// SlotCard is one slot: its state ring and name and, while busy, the
// Issue, stage and time of its job, whose local log it opens. The Issue is
// read from its repository and drawn with the shared Issue element.
function SlotCard({ card, now, githubHost }: { card: RunnerCard; now: number; githubHost: string }) {
  const j = card.job
  const read = useSlotIssue(githubHost, j)
  const title = `${providerTitle(card.provider)} ${card.n}`
  return (
    <li data-slot-card={`${card.provider}-${card.n}`} data-state={card.state} className="flex min-w-0 flex-col gap-2 rounded-lg border border-border-subtle bg-background p-3">
      <div className="flex items-center gap-3">
        <StateRing state={card.state} />
        <div className="flex min-w-0 flex-col">
          <p className="truncate text-sm font-medium">{title}</p>
          <p className="text-sm text-muted-foreground">{stateText[card.state]}</p>
        </div>
      </div>
      {j && <SlotJob job={j} now={now} view={slotIssueView(j, read)} loading={read.loading} onChanged={read.onChanged} />}
    </li>
  )
}

// SlotJob is a busy slot's job. With its Issue read it shows the shared
// Issue element; otherwise the Issue link (or the repository, for a job
// without an Issue) and why the Issue is not shown. It always shows the
// stage, the time and the job's log.
export function SlotJob({
  job: j,
  now,
  view,
  loading,
  onChanged,
}: {
  job: HostJob
  now: number
  view: SlotIssueView
  loading: ReadonlySet<string>
  onChanged: (changes: Change[]) => void
}) {
  const took = elapsed(j.startedAt, now)
  const found = view.kind === 'found'
  return (
    <div className="flex min-w-0 flex-col gap-2 text-sm" data-slot="slot-job">
      {view.kind === 'found' && (
        <LoadingContext value={loading}>
          <IssueItem issue={view.issue} repo={view.repo} access={view.access} onChanged={onChanged} stacked />
        </LoadingContext>
      )}
      <p className="break-words">
        {found ? null : j.issue ? <IssueLink repo={j.repo} issue={j.issue} /> : <span className="font-medium break-all">{j.repo}</span>}
        <span className="text-muted-foreground">
          {found ? '' : ' · '}
          {found && `${j.repo} · `}
          {j.stage}
          {took && ` · ${took}`}
        </span>
      </p>
      {view.kind === 'reading' && <SectionLoading label="Reading the Issue…" data-loading="slot-issue" />}
      {view.kind === 'failed' && (
        <p className="break-words text-danger" data-slot="slot-issue-error">
          Issue could not be read: {view.error.code}: {view.error.message}
        </p>
      )}
      {view.kind === 'missing' && (
        <p className="break-words text-muted-foreground" data-slot="slot-issue-missing">
          #{j.issue} is not among the open Issues of {j.repo}.
        </p>
      )}
      <div>
        <JobLogDialog id={j.id} title={`${j.stage} of ${j.issue ? `${j.repo}#${j.issue}` : j.repo}`} />
      </div>
    </div>
  )
}

// WorkerCard is what status read of one installation at the Worker, under its
// account: the queue with the jobs in it, diagnostics and registered
// repositories, each with its own error. What is about the whole read, the
// build and the note of a read without a station, is on the first card.
function WorkerCard({ worker: w, n, first, open, has }: { worker: WorkerReport; n?: NibfinReport; first: boolean; open?: Opener; has: (api: string) => boolean }) {
  const q = w.queue
  const regs = w.repos ?? []
  const account = w.owner ?? (w.installation ? `installation ${w.installation}` : '')
  // Without a station here no queue is read, and the note says why.
  const stationless = n !== undefined && n.source !== 'host'
  return (
    <Card className="gap-4 border-border-subtle py-4" data-card="worker">
      <CardHeader className="flex flex-col gap-3 px-4 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between sm:px-6">
        <div className="flex min-w-0 flex-col gap-1.5">
          <CardTitle>
            <h2 className="flex flex-wrap items-center gap-x-2 text-base">
              <CloudCog aria-hidden="true" className="size-5 shrink-0" />
              Nibfin Worker{account && <span className="font-normal min-w-0 break-all text-muted-foreground">of {account}</span>}
            </h2>
          </CardTitle>
          <CardDescription className="break-all">
            {w.url}
            {first && n?.build && ` · build ${n.build.slice(0, 12)}`}
          </CardDescription>
        </div>
        <HostCommands worker={w} open={open} has={has} />
      </CardHeader>
      <CardContent className="flex flex-col gap-3 px-4 sm:px-6">
        {q ? (
          <dl className={cn('grid grid-cols-2 gap-3 text-sm', q.verification ? 'sm:grid-cols-3 lg:grid-cols-5' : 'sm:grid-cols-4')} data-slot="queue">
            <Stat label="Queued" value={q.queued} />
            <Stat label="Running" value={q.running} />
            <Stat label="Stations online" value={`${q.hostsOnline} of ${q.hostsTotal}`} />
            <Stat label="Registered" value={regs.length} />
            {q.verification && <Stat label="Verification jobs busy" value={`${q.verification.busy} of ${q.verification.total}`} />}
          </dl>
        ) : stationless ? (
          !w.reposError && (
            <dl className="text-sm" data-slot="registrations">
              <Stat label="Registered" value={regs.length} />
            </dl>
          )
        ) : (
          w.queueError && <ErrorText error={w.queueError} />
        )}
        {first && n?.buildError && <ErrorText error={n.buildError} />}
        <QueueJobs jobs={w.jobs ?? []} id={`jobs-${w.installation ?? w.url}`} />
        {w.jobsError && <ErrorText error={w.jobsError} />}
        {(w.diagnostics ?? []).map((d) => (
          <Note key={`${d.repo} ${d.code}`} tone="warning" data-note="worker-diagnostic">
            <span className="font-medium">{d.repo}</span>: {d.message} (<code>{d.code}</code>)
          </Note>
        ))}
        {w.reposError && <ErrorText error={w.reposError} />}
        {first && n?.note && (
          <Note tone="info" data-note="gist-source">
            {n.note}
          </Note>
        )}
      </CardContent>
    </Card>
  )
}

// QueueJobs lists a Worker's queued and running jobs in its order. Without
// any it shows nothing: the counts above say how many there are, and an
// earlier Worker sends no list. It is read-only.
function QueueJobs({ jobs, id }: { jobs: WorkerJob[]; id: string }) {
  if (jobs.length === 0) return null
  return (
    <div className="flex flex-col gap-2" data-slot="queue-jobs">
      <h3 id={id} className="text-sm font-medium">
        Queued and running jobs
      </h3>
      <ul aria-labelledby={id} className="flex flex-col divide-y divide-border-subtle rounded-lg border border-border-subtle bg-background">
        {jobs.map((j, i) => (
          <QueueJob key={i} job={j} />
        ))}
      </ul>
    </div>
  )
}

// QueueJob is one job: what it is about, its stage and state, a running
// job's host and, while it waits, why.
function QueueJob({ job: j }: { job: WorkerJob }) {
  return (
    <li data-queue-job data-state={j.state} className="flex min-w-0 flex-col gap-1.5 p-3 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5">
        <p className="min-w-0 break-words">
          {j.issue ? <IssueLink repo={j.repo} issue={j.issue} /> : <span className="font-medium">{`${j.repo}@${(j.sha ?? '').slice(0, 12)}`}</span>}
          <span className="text-muted-foreground"> · {j.stage}</span>
        </p>
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          <Tag slot="job-state" icon={j.state === 'running' ? LoaderCircle : Clock} label={j.state === 'running' ? { text: 'Running', tone: 'info' } : { text: 'Queued', tone: 'neutral' }} />
          {j.host && (
            <Tag
              slot="job-host"
              icon={j.online ? Server : ServerOff}
              label={j.online ? { text: `${j.host} · online`, tone: 'success' } : { text: `${j.host} · offline`, tone: 'warning' }}
            />
          )}
        </div>
      </div>
      {j.waiting && (
        <p data-slot="waiting" className="break-words text-muted-foreground">
          {sentence(waitingWords(j.waiting), j.waiting)}
        </p>
      )}
    </li>
  )
}

// sentence starts a reason in words with a capital; a code stays as it is.
function sentence(words: string, code: string): string {
  return words === code ? code : words.charAt(0).toUpperCase() + words.slice(1)
}

function Stat({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="font-heading text-lg font-semibold tabular-nums">{value}</dd>
    </div>
  )
}

// window24 is the last 24 hours up to now.
function window24(now: number): { from: string; to: string } {
  return { from: new Date(now - 24 * 3600_000).toISOString(), to: new Date(now).toISOString() }
}

// barLabel names one record of a lane: its Issue, stage, result and time.
function barLabel(b: LaneBar): string {
  const r = b.record
  const subject = r.issue ? `${r.repo}#${r.issue}` : r.repo
  return `${subject} · ${r.stage} · ${r.result} · ${clock(Date.parse(r.startedAt))}–${clock(Date.parse(r.endedAt))}`
}

// BusyLanes is the "Last 24 hours" card: this host's agent jobs from the
// Worker's records, packed into lanes, one per concurrent job. Without the
// records it says why and shows the local state only (Proposal R9.5).
function BusyLanes({ n, nh }: { n?: NibfinReport; nh?: NibfinHostReport }) {
  const now = useNow()
  const why = recordsNote(n)
  const w = hostWorker(n)
  const { from, to } = window24(now)
  const lanes: Lane[] = w && !why ? busyLanes(w.records ?? [], nh?.name, from, to) : []
  const ticks = hourTicks(from, to)
  return (
    <Card className="gap-4 border-border-subtle py-4" data-card="timeline" role="region" aria-labelledby="timeline-title">
      <CardHeader className="px-4 sm:px-6">
        <CardTitle>
          <h2 id="timeline-title" className="flex items-center gap-2 text-base">
            <History aria-hidden="true" className="size-5 shrink-0" />
            Last 24 hours
          </h2>
        </CardTitle>
        <CardDescription>When this host was busy, from the Nibfin Worker&apos;s job records. Each lane is one job at a time.</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 px-4 sm:px-6">
        {why ? (
          <Note tone="warning" data-note="records-error">
            The last 24 hours are not available; this view shows the local state only. {why.code}: {why.message}
          </Note>
        ) : lanes.length === 0 ? (
          <p className="text-sm text-muted-foreground" data-slot="no-records">
            No job of this host in the last 24 hours.
          </p>
        ) : (
          <>
            <ul className="flex flex-col gap-2" aria-label="Busy lanes">
              {lanes.map((l, i) => (
                <li key={i} data-lane={i + 1} className="grid gap-1.5 sm:grid-cols-[6rem_1fr] sm:items-center sm:gap-3">
                  <p className="text-sm text-muted-foreground">
                    Lane {i + 1} · {l.bars.length} {l.bars.length === 1 ? 'job' : 'jobs'}
                  </p>
                  <div className="relative h-7 rounded-md border border-border-subtle bg-muted/50">
                    {ticks.map((t) => (
                      <span key={t.at} aria-hidden="true" className="absolute inset-y-0 w-px bg-border-subtle" style={{ left: `${t.x * 100}%` }} />
                    ))}
                    {l.bars.map((b, k) => (
                      <span
                        key={k}
                        role="img"
                        aria-label={barLabel(b)}
                        title={barLabel(b)}
                        data-period={b.failed ? 'failed' : 'busy'}
                        className={cn('absolute inset-y-1 rounded-sm', b.failed ? 'bg-danger' : 'bg-primary')}
                        style={{ left: `${b.x * 100}%`, width: `${b.width * 100}%`, minWidth: '3px' }}
                      />
                    ))}
                  </div>
                </li>
              ))}
            </ul>
            <div className="grid sm:grid-cols-[6rem_1fr] sm:gap-3" aria-hidden="true">
              <span className="hidden sm:block" />
              <div className="relative h-4 text-xs text-muted-foreground tabular-nums" data-slot="axis">
                {ticks.map((t) => (
                  <span
                    key={t.at}
                    className={cn('absolute top-0 whitespace-nowrap', t.x < 0.06 ? '' : t.x > 0.94 ? '-translate-x-full' : '-translate-x-1/2')}
                    style={{ left: `${t.x * 100}%` }}
                  >
                    {clock(t.at)}
                  </span>
                ))}
              </div>
            </div>
            <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground" aria-label="Legend">
              <li className="flex items-center gap-1.5">
                <span aria-hidden="true" className="inline-block h-2.5 w-4 rounded-sm bg-primary" />
                Succeeded
              </li>
              <li className="flex items-center gap-1.5">
                <span aria-hidden="true" className="inline-block h-2.5 w-4 rounded-sm bg-danger" />
                Failed
              </li>
            </ul>
          </>
        )}
      </CardContent>
    </Card>
  )
}

// UpgradeCard opens upgrade, which moves this host's nibfin-host to the
// latest image.
function UpgradeCard({ open }: { open?: Opener }) {
  return (
    <Card className="gap-4 border-border-subtle py-4" data-card="upgrade">
      <CardHeader className="flex flex-col gap-3 px-4 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between sm:px-6">
        <div className="flex min-w-0 flex-col gap-1.5">
          <CardTitle>
            <h2 className="flex items-center gap-2 text-base">
              <ArrowUpCircle aria-hidden="true" className="size-5 shrink-0" />
              Upgrade
            </h2>
          </CardTitle>
          <CardDescription className="break-words">
            Move this host&apos;s nibfin-host to the latest Nibfin image. Running jobs keep their image.
          </CardDescription>
        </div>
        <div className="flex w-full flex-wrap gap-2 sm:w-auto">
          <Button variant="outline" size="sm" disabled={!open} onClick={() => open?.('upgrade', '')} data-open="upgrade" className="flex-1 sm:flex-none">
            <ArrowUpCircle aria-hidden="true" />
            Upgrade…
          </Button>
        </div>
      </CardHeader>
    </Card>
  )
}
