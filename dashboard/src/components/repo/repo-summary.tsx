import { useEffect, useState, type ReactNode } from 'react'
import { CircleAlert, CircleCheck, CircleHelp, CircleMinus, ExternalLink, Rocket, TriangleAlert, type LucideIcon } from 'lucide-react'

import { tones, type Tone } from '@/components/issue/tones'
import { OperationDialog } from '@/components/operation'
import { Note } from '@/components/shell/note'
import { SectionLoading } from '@/components/shell/section-loading'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { commandByApi, loadCommands } from '@/lib/commands'
import { useLoading } from '@/lib/loading-context'
import type { Command } from '@/lib/operation'
import { loadingLabels, type Loading } from '@/lib/partial'
import { imageLight, runsLight, workerLight, type Light } from '@/lib/nibfin'
import { useReadOnly, type RepoViewData } from '@/lib/repo-source'
import type { Outcome } from '@/lib/session'
import { ownerRepo, repoHost } from '@/lib/status'
import { cn, formatTime } from '@/lib/utils'

// The command schema is loaded once per page; a failed load is tried again
// the next time a repository opens.
let commandsLoad: Promise<Outcome<Command[]>> | null = null

function useCommands(): Outcome<Command[]> | undefined {
  const [loaded, setLoaded] = useState<Outcome<Command[]>>()
  useEffect(() => {
    let live = true
    commandsLoad ??= loadCommands()
    const p = commandsLoad
    void p.then((r) => {
      if (!r.ok && commandsLoad === p) commandsLoad = null
      if (live) setLoaded(r)
    })
    return () => {
      live = false
    }
  }, [])
  return loaded
}

const linkClass = 'rounded-sm text-link underline-offset-4 hover:underline'

export interface RepoSummaryProps {
  data: RepoViewData
  // onFinished reads the repository again after an init or upgrade.
  onFinished: () => void
}

// RepoSummary heads the repository view: the repository's link on its own
// host and, when the data says how it was read from nibfin-host and the
// Nibfin Worker (the Dashboard's read), the registration, the health lights
// and init through the operation dialog. The public live data says nothing of
// that, so it gets neither; read-only, init is not offered.
export function RepoSummary({ data, onFinished }: RepoSummaryProps) {
  const loading = useLoading()
  const readOnly = useReadOnly()
  const name = ownerRepo(data.repo)
  const rest = loadingLabels(loading, ['permission', 'host', 'latestImage'])
  const read = data.nibfin !== undefined
  return (
    <Card className="gap-4 border-border-subtle py-4" data-slot="repo-summary">
      <CardHeader className="flex flex-wrap items-start justify-between gap-3 px-4 sm:px-5">
        <div className="flex min-w-0 flex-col gap-2">
          <h2 className="min-w-0 text-lg font-semibold tracking-tight break-all">
            <a href={`https://${repoHost(data.repo)}/${name}`} target="_blank" rel="noreferrer" className={linkClass} data-slot="repo-link">
              {name}
              <ExternalLink aria-hidden="true" className="ms-1 inline size-4 align-[-0.125em]" />
              <span className="sr-only"> (opens GitHub)</span>
            </a>
          </h2>
          <p className="text-sm text-muted-foreground">on {repoHost(data.repo)}</p>
        </div>
        {!readOnly && read && <InitAction repo={data.repo} onFinished={onFinished} />}
      </CardHeader>
      {(read || rest.length > 0) && (
        <CardContent className="flex flex-col gap-3 px-4 sm:px-5">
          {read && <Health data={data} loading={loading} />}
          {rest.length > 0 && <SectionLoading label={`Still reading: ${rest.join(', ')}`} data-loading="summary" />}
        </CardContent>
      )}
    </Card>
  )
}

// lights pairs each tone with the colour of its light. The light only
// repeats what the icon and the label beside it say.
const lights: Record<Tone, string> = {
  neutral: 'bg-muted-foreground ring-muted',
  info: 'bg-info ring-info-bg',
  success: 'bg-success ring-success-bg',
  warning: 'bg-warning ring-warning-bg',
  danger: 'bg-danger ring-danger-bg',
}

type DataAttrs = Record<`data-${string}`, string>

// HealthCard is one health light of the summary: its title beside a light
// in the state's tone, then the state and its detail line. A card still
// being read shows an empty light.
function HealthCard({ title, tone, children, ...data }: { title: string; tone?: Tone; children: ReactNode } & DataAttrs) {
  return (
    <section aria-label={title} className="flex min-w-0 flex-col gap-2 rounded-lg border border-border-subtle p-3" data-tone={tone ?? 'loading'} {...data}>
      <h3 className="flex items-center gap-2 text-xs font-medium text-muted-foreground">
        <span aria-hidden="true" className={cn('size-3 shrink-0 rounded-full', tone ? cn('ring-4', lights[tone]) : 'border border-muted-foreground')} />
        {title}
      </h3>
      {children}
    </section>
  )
}

function StateBadge({ tone, icon: Icon, label }: { tone: Tone; icon: LucideIcon; label: string }) {
  return (
    <Badge variant="outline" className={cn('h-auto max-w-full text-left whitespace-normal', tones[tone])}>
      <Icon aria-hidden="true" />
      {label}
    </Badge>
  )
}

const lightIcons: Record<Light['tone'], LucideIcon> = {
  success: CircleCheck,
  danger: CircleAlert,
  warning: TriangleAlert,
  neutral: CircleMinus,
}

// LightCard is one health light with its label and detail.
function LightCard({ title, light, slot }: { title: string; light: Light; slot: string }) {
  return (
    <HealthCard title={title} tone={light.tone} data-slot={slot}>
      <div className="flex min-w-0 flex-col items-start gap-1" data-state={light.tone}>
        <StateBadge tone={light.tone} icon={lightIcons[light.tone]} label={light.label} />
        {light.detail && <span className="max-w-full min-w-0 wrap-anywhere text-muted-foreground">{light.detail}</span>}
      </div>
    </HealthCard>
  )
}

// Health is whether the repository is registered with the Worker (Proposal
// R5.49, R9.4, R9.15), then three lights from status's data only: whether
// Nibfin's latest job succeeded, this host's nibfin-host image, and the
// Worker connection. A light still loading shows its own loading state.
function Health({ data, loading }: { data: RepoViewData; loading: Loading }) {
  const view = { nibfin: data.nibfin, host: data.host ?? { host: {}, memory: { totalKB: 0, availableKB: 0 }, providers: [] } }
  return (
    <>
      <RegistrationLine data={data} loading={loading} />
      <div className="grid gap-3 text-sm sm:grid-cols-3" data-slot="health">
        {loading.has('lastJob') ? (
          <HealthCard title="Nibfin runs" data-slot="nibfin-run">
            <SectionLoading label="Reading the last job…" data-loading="lastJob" />
          </HealthCard>
        ) : (
          <LightCard title="Nibfin runs" light={runsLight(data)} slot="nibfin-run" />
        )}
        {loading.has('host') ? (
          <HealthCard title="Image" data-slot="image">
            <SectionLoading label="Reading the host…" data-loading="host" />
          </HealthCard>
        ) : (
          <LightCard title="Image" light={imageLight(view, data.latestImage)} slot="image" />
        )}
        {loading.has('host') || loading.has('nibfin') ? (
          <HealthCard title="Worker connection" data-slot="worker">
            <SectionLoading label="Reading the Worker…" data-loading="worker" />
          </HealthCard>
        ) : (
          <LightCard title="Worker connection" light={workerLight(view)} slot="worker" />
        )}
      </div>
    </>
  )
}

// RegistrationLine says whether the repository is registered with the
// Worker (Proposal R5.50), by whom and when.
function RegistrationLine({ data, loading }: { data: RepoViewData; loading: Loading }) {
  if (loading.has('registered')) return <SectionLoading label="Reading the registration…" data-loading="registered" />
  if (data.registered === true) {
    const r = data.registration
    return (
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm" data-slot="registered" data-registered="yes">
        <StateBadge tone="success" icon={CircleCheck} label="Registered with the Nibfin Worker" />
        {r?.by && <span className="text-muted-foreground">by {r.by}</span>}
        {r?.at && (
          <span className="text-muted-foreground">
            on <time dateTime={r.at}>{formatTime(r.at)}</time>
          </span>
        )}
      </p>
    )
  }
  if (data.registered === false) {
    return (
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm" data-slot="registered" data-registered="no">
        <StateBadge tone="warning" icon={TriangleAlert} label="Not registered" />
        <span className="text-muted-foreground">Init registers it with your Nibfin Worker.</span>
      </p>
    )
  }
  return (
    <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm" data-slot="registered" data-registered="unknown">
      <StateBadge tone="warning" icon={CircleHelp} label="Registration unknown" />
      {data.registeredError && (
        <span className="break-words text-danger">
          {data.registeredError.code}: {data.registeredError.message}
        </span>
      )}
    </p>
  )
}

// InitAction offers init (R9.15); the server's plan decides what it does.
function InitAction({ repo, onFinished }: { repo: string; onFinished: () => void }) {
  const commands = useCommands()
  const [open, setOpen] = useState(false)
  const init = commands?.ok ? commandByApi(commands.value, 'init') : undefined
  const reason = !commands
    ? undefined
    : !commands.ok
        ? `Commands could not be loaded: ${commands.error.code}: ${commands.error.message}`
        : !init
            ? 'The server offers no init command.'
            : undefined
  return (
    <div className="flex min-w-0 flex-col gap-2 sm:items-end" data-slot="repo-actions">
      <Button size="sm" disabled={!init} data-action="init" onClick={() => setOpen(true)}>
        <Rocket aria-hidden="true" />
        Init
      </Button>
      {reason && (
        <Note tone="warning" className="max-w-full sm:max-w-xs" data-note="commands">
          {reason}
        </Note>
      )}
      {open && init && (
        <OperationDialog
          command={init}
          open
          onOpenChange={(o) => {
            if (!o) setOpen(false)
          }}
          onFinished={onFinished}
          initial={{ repo }}
        />
      )}
    </div>
  )
}
