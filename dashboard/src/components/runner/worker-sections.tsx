import type { ReactNode } from 'react'
import { ArrowUpCircle, Clock, CloudCog, ExternalLink, History, KeyRound, Layers, ListChecks, LoaderCircle, LogIn, Minus, Network, Plus, Server, ServerOff, Settings2, ShieldOff, Ticket, type LucideIcon } from 'lucide-react'

import { IssueItem } from '@/components/issue'
import { Note } from '@/components/shell/note'
import { SectionLoading } from '@/components/shell/section-loading'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { useLocalData } from '@/lib/data-source'
import type { Change } from '@/lib/issue'
import { LoadingContext } from '@/lib/loading-context'
import { providerTitle } from '@/lib/login'
import type { Values } from '@/lib/operation'
import { hostWorker, jobStates, localStation, recordsNote, sharedPlacesWords, sharesStationPlaces, stationJobs, verificationSlots, waitingWords, issueClosedWords, stoppedByClose, type StationJobs, type VerificationSlots } from '@/lib/nibfin'
import { elapsed, slotIssueView, type Label, type SlotIssueView } from '@/lib/runner'
import type { HostJob, HostSlot, NibfinHostReport, NibfinReport, PersonView, ProviderReport, WorkerJob, WorkerRecord, WorkerReport } from '@/lib/status'
import { cn, formatTime } from '@/lib/utils'

import { ConcurrencyChart } from './concurrency-chart'
import { ErrorText, HostCard, Tag } from './host-card'
import { JobLogDialog } from './job-log-dialog'
import { SharedStations } from './shared-stations'
import { StateRing } from './state-ring'
import { useNow } from './use-now'
import { useSlotIssue } from './use-slot-issue'

// Opens a command's dialog, as the Station view does: preset is the provider
// to pick, or the initial values of the fields with its keys.
export type Opener = (api: string, preset: string | Values) => void

const linkClass = 'rounded-sm font-medium text-link underline-offset-2 hover:underline'

// WorkerSections is the Station view's body (Proposal R9.5, R9.17): the host
// with this host's nibfin-host and memory budget, the station's concurrent
// jobs with the running ones, one section per provider, the verification
// slots apart from them, the Workers with their connection and queue, and the
// jobs running at once over the last 24 hours from the Worker's job records. A
// host that could not be read shows why; no count is invented for it.
export function WorkerSections({ data, open, has }: { data: PersonView; open?: Opener; has: (api: string) => boolean }) {
  const now = useNow()
  const localData = useLocalData()
  const host = data.host
  const n = data.nibfin
  const nh = host.nibfinHost
  const local = localStation(data)
  const station = local.kind === 'station' && nh ? stationJobs(nh) : undefined
  const verification = local.kind === 'station' && nh ? verificationSlots(nh) : undefined
  const slots = station ? (nh?.slots ?? []) : []
  const providers: ProviderReport[] = [...(host.providers ?? [])]
  for (const s of slots) {
    if (!providers.some((p) => p.provider === s.provider)) providers.push({ provider: s.provider, loggedIn: false })
  }
  return (
    <>
      {localData && (
        <HostCard host={host}>
          <NibfinHostState n={n} nh={nh} open={has('station-add') ? open : undefined} />
        </HostCard>
      )}
      {localData && local.kind === 'unknown' && (
        <Note tone="warning" data-note="host-unknown">
          This host&apos;s nibfin-host could not be read, so its station and jobs are not shown; the host card above says why. The Dashboard
          never starts the machine.
        </Note>
      )}
      {localData && station && (station.total > 0 || station.jobs.length > 0 || station.waiting > 0) && (
        <JobsCard station={station} shared={sharesStationPlaces(data)} now={now} githubHost={data.githubHost} />
      )}
      {localData &&
        local.kind !== 'unknown' &&
        providers.map((p) => (
          <ProviderSection
            key={p.provider}
            provider={p}
            slot={slots.find((s) => s.provider === p.provider)}
            installed={local.kind === 'station'}
            open={open}
            has={has}
          />
        ))}
      {localData && verification && <VerificationCard slots={verification} />}
      {(n?.workers ?? []).map((w, i) => (
        <WorkerCard key={w.installation ?? w.url} worker={w} n={n} first={i === 0} open={open} has={has} />
      ))}
      {n?.error && (
        <Note tone="warning" data-note="nibfin-error">
          {n.error.code}: {n.error.message}
        </Note>
      )}
      <Last24Hours n={n} nh={nh} />
      {localData && <UpgradeCard open={has('upgrade') ? open : undefined} />}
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
      <p className="text-sm wrap-anywhere text-muted-foreground">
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

// ProviderSection is one provider's login, its busy jobs and its commands.
// slot is the provider's entry while it is on the station.
function ProviderSection({
  provider,
  slot,
  installed,
  open,
  has,
}: {
  provider: ProviderReport
  slot?: HostSlot
  installed: boolean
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
          <p className="text-sm text-muted-foreground" data-slot="provider-busy">
            {slot ? `${slot.busy} busy on this station` : `Not on ${installed ? 'this station' : 'this machine'}.`}
          </p>
        </div>
        <div className="flex w-full flex-wrap gap-2 sm:w-auto">
          <OpenButton api="login" provider={p} open={open} has={has} icon={LogIn}>
            Log in…
          </OpenButton>
          <OpenButton api="station-add" provider={p} open={open} has={has} icon={slot ? Settings2 : Plus}>
            {slot ? 'Station options…' : 'Add to station…'}
          </OpenButton>
          <OpenButton api="station-remove" provider={p} open={open} has={has} icon={Minus}>
            Remove from station…
          </OpenButton>
        </div>
      </CardHeader>
    </Card>
  )
}

// JobsCard is the station's concurrent jobs, which its providers share: busy
// of total, a ring per job and the running jobs.
function JobsCard({ station, shared, now, githubHost }: { station: StationJobs; shared: boolean; now: number; githubHost: string }) {
  return (
    <Card className="gap-4 border-border-subtle py-4" data-card="station" role="region" aria-labelledby="station-jobs-title">
      <CardHeader className="px-4 sm:px-6">
        <CardTitle>
          <h2 id="station-jobs-title" className="flex items-center gap-2 text-base">
            <Layers aria-hidden="true" className="size-5 shrink-0" />
            Concurrent jobs
          </h2>
        </CardTitle>
        <CardDescription>One count for the station, which all its providers share.</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 px-4 sm:px-6">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <p className="font-heading text-lg font-semibold tabular-nums" data-slot="station-count">
            {station.busy} busy of {station.total}
          </p>
          <Tag slot="jobs-auto" label={{ text: station.auto ? 'Automatic' : 'Fixed', tone: 'neutral' }} />
          {!station.online && <Tag slot="station-state" icon={ServerOff} label={{ text: 'Offline', tone: 'warning' }} />}
          {station.waiting > 0 && (
            <Tag slot="jobs-waiting" icon={Clock} label={{ text: `${station.waiting} ${station.waiting === 1 ? 'job waits' : 'jobs wait'} for a free place`, tone: 'neutral' }} />
          )}
        </div>
        {shared && (
          <p className="text-sm break-words text-muted-foreground" data-slot="shared-places">
            {sharedPlacesWords}
          </p>
        )}
        <div className="flex flex-wrap gap-2" aria-hidden="true" data-slot="job-rings">
          {jobStates(station.total, station.busy, station.online).map((state, i) => (
            <StateRing key={i} state={state} />
          ))}
        </div>
        {station.jobs.length > 0 && (
          <ul aria-label="Running jobs" className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {station.jobs.map((j) => (
              <RunningJob key={j.id} job={j} now={now} githubHost={githubHost} />
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}

// RunningJob is one running job with its provider. Its Issue is read from its
// repository and drawn with the shared Issue element.
function RunningJob({ job, now, githubHost }: { job: HostJob; now: number; githubHost: string }) {
  const read = useSlotIssue(githubHost, job)
  return (
    <li data-running-job={job.id} className="flex min-w-0 flex-col gap-2 rounded-lg border border-border-subtle bg-background p-3">
      {job.provider && <p className="text-sm font-medium">{providerTitle(job.provider)}</p>}
      <SlotJob job={job} now={now} view={slotIssueView(job, read)} loading={read.loading} onChanged={read.onChanged} />
    </li>
  )
}

// VerificationCard is the station's verification jobs, which are apart from
// the concurrent jobs above: busy of total, a ring per slot and whether the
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
        <CardDescription>For verification runs only, apart from the concurrent agent jobs.</CardDescription>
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

// SlotJob is a running job. With its Issue read it shows the shared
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
  // Without a station here the queue is read with the App user token; the
  // note says why the job records are not read, and a failed queue read shows.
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
            <Stat label="Registered" value={w.repos === null ? 'Not read' : regs.length} />
            {q.verification && <Stat label="Verification jobs busy" value={`${q.verification.busy} of ${q.verification.total}`} />}
          </dl>
        ) : stationless ? (
          <>
            {!w.reposError && (
              <dl className="text-sm" data-slot="registrations">
                <Stat label="Registered" value={w.repos === null ? 'Not read' : regs.length} />
              </dl>
            )}
            {w.queueError && <ErrorText error={w.queueError} />}
          </>
        ) : (
          w.queueError && <ErrorText error={w.queueError} />
        )}
        {first && n?.buildError && <ErrorText error={n.buildError} />}
        <SharedStations stations={q?.sharedStations ?? []} id={`shared-${w.installation ?? w.url}`} />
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

// A station's or host's name may have no place to break it, so its tag gives
// up the badge's fixed width and wraps the name anywhere.
const longNameTag = 'max-w-full shrink wrap-anywhere [&>svg]:shrink-0'

// QueueJob is one job: what it is about, its stage and state, a running
// job's host and, while it waits, why.
function QueueJob({ job: j }: { job: WorkerJob }) {
  return (
    <li data-queue-job data-state={j.state} className="flex min-w-0 flex-col gap-1.5 p-3 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5">
        <p className="min-w-0 break-words">
          {j.issue ? <IssueLink repo={j.repo} issue={j.issue} /> : <span className="font-medium">{j.sha ? `${j.repo}@${j.sha.slice(0, 12)}` : j.repo}</span>}
          <span className="text-muted-foreground"> · {j.stage}</span>
        </p>
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          <Tag slot="job-state" icon={j.state === 'running' ? LoaderCircle : Clock} label={j.state === 'running' ? { text: 'Running', tone: 'info' } : { text: 'Queued', tone: 'neutral' }} />
          {j.station && <Tag slot="job-station" className={longNameTag} icon={Server} label={{ text: j.station, tone: 'neutral' }} />}
          {j.host && (
            <Tag
              className={longNameTag}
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

// Last24Hours is the "Last 24 hours" card: how many of this station's agent
// jobs ran at once, from the Worker's records and the jobs running now.
// Without the records it says why and shows the local state only (Proposal
// R9.5).
function Last24Hours({ n, nh }: { n?: NibfinReport; nh?: NibfinHostReport }) {
  const now = useNow()
  const localData = useLocalData()
  const why = recordsNote(n)
  const w = hostWorker(n)
  const station = nh ? stationJobs(nh) : undefined
  const { from, to } = window24(now)
  return (
    <Card className="gap-4 border-border-subtle py-4" data-card="timeline" role="region" aria-labelledby="timeline-title">
      <CardHeader className="px-4 sm:px-6">
        <CardTitle>
          <h2 id="timeline-title" className="flex items-center gap-2 text-base">
            <History aria-hidden="true" className="size-5 shrink-0" />
            Last 24 hours
          </h2>
        </CardTitle>
        <CardDescription>
          {localData
            ? 'How many jobs ran at once, from the Nibfin Worker\u2019s job records and the jobs running now.'
            : 'The jobs the Nibfin Worker finished, from its job records.'}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 px-4 sm:px-6">
        {!localData ? (
          <WorkerRecords n={n} />
        ) : why ? (
          <Note tone="warning" data-note="records-error">
            The last 24 hours are not available; this view shows the local state only. {why.code}: {why.message}
          </Note>
        ) : (
          <ConcurrencyChart
            records={w?.records ?? []}
            running={station?.jobs ?? []}
            hostName={nh?.name}
            total={station?.total ?? 0}
            from={from}
            to={to}
          />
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

// recordLabel is a finished job's result: success, the neutral stop of a
// closed Issue, or its failure code.
function recordLabel(result: string): Label {
  if (result === 'success') return { text: 'success', tone: 'success' }
  if (stoppedByClose(result)) return { text: issueClosedWords, tone: 'neutral' }
  return { text: result, tone: 'danger' }
}

// WorkerRecords lists the jobs each Worker finished in the last 24 hours,
// newest first, for a view without a local station: the chart of one
// station's jobs running at once needs this host's own jobs. A Worker whose
// records were not read says why.
function WorkerRecords({ n }: { n?: NibfinReport }) {
  const workers = n?.workers ?? []
  if (workers.length === 0) {
    return <p className="text-sm text-muted-foreground" data-state="no-records">No Worker was read.</p>
  }
  return (
    <>
      {workers.map((w) => {
        const records: WorkerRecord[] = [...(w.records ?? [])].sort((a, b) => Date.parse(b.endedAt) - Date.parse(a.endedAt))
        const who = w.owner ?? `installation ${w.installation ?? ''}`
        if (w.statusError) {
          return (
            <Note key={w.installation ?? w.url} tone="warning" data-note="records-error">
              {who}: the last 24 hours are not available. {w.statusError.code}: {w.statusError.message}
            </Note>
          )
        }
        return (
          <div key={w.installation ?? w.url} className="flex flex-col gap-2" data-slot="records">
            <h3 className="text-sm font-medium">{who}</h3>
            {records.length === 0 ? (
              <p className="text-sm text-muted-foreground">No finished jobs in the last 24 hours.</p>
            ) : (
              <ul className="flex flex-col divide-y divide-border-subtle rounded-lg border border-border-subtle bg-background">
                {records.map((r, i) => (
                  <li key={i} className="flex flex-wrap items-baseline gap-x-3 gap-y-1 px-3 py-2 text-sm">
                    <span className="font-medium">{r.stage}</span>
                    <span className="min-w-0 break-all text-muted-foreground">{r.issue ? `${r.repo}#${r.issue}` : r.repo}</span>
                    <Tag slot="record-result" label={recordLabel(r.result)} />
                    <span className="text-xs text-muted-foreground">
                      {r.host} · {formatTime(r.endedAt)}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )
      })}
    </>
  )
}
