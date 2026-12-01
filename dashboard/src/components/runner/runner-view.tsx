import { useState, type ReactNode } from 'react'
import { CloudCog, KeyRound, LogIn, Minus, Plus, Server, type LucideIcon } from 'lucide-react'

import { OperationDialog } from '@/components/operation'
import { Note } from '@/components/shell/note'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { commandByApi } from '@/lib/commands'
import type { Change } from '@/lib/issue'
import { providerTitle } from '@/lib/login'
import type { Command, Values } from '@/lib/operation'
import { busyIssue, providerPreset, slotsByProvider } from '@/lib/runner'
import { onWorkerPath } from '@/lib/nibfin'
import { noRunner } from '@/lib/shell'
import type { Activity, ApiError, HostReport, PersonView, ProviderReport, RunnerState } from '@/lib/status'

import { BusyTimeline } from './busy-timeline'
import { ErrorText, HostCard, Tag } from './host-card'
import { RunnerTile } from './runner-tiles'
import { useActivity, useNow, type ActivityView } from './use-activity'
import { useCommands, type CommandsState } from './use-commands'
import { WorkerSections } from './worker-sections'

const code = 'rounded-sm bg-[var(--nf-code-bg)] px-1.5 py-0.5 font-mono text-[0.85em] break-words text-[var(--nf-code)]'

type Opener = (api: string, provider: string) => void

// RunnerView shows this host's runner state: the machine and its memory
// gauge, each provider's login and Runner tiles with what each Runner is
// doing, and each Runner's busy periods of the last 24 hours. On status's
// Worker path these come from nibfin-host and the Nibfin Worker
// (WorkerSections), and upgrade is offered too. It opens runner add, runner
// remove, login, setup and upgrade in the operation dialog. onFinished
// reads the status again after a dialog that applied something; each newer
// status read reads the activity again. A busy Runner's Issue that data
// lists is drawn with the shared Issue element; onChanged applies its
// confirmed pause and resume changes, as in the person view.
export function RunnerView({
  data,
  onChanged,
  onFinished,
}: {
  data: PersonView
  onChanged: (changes: Change[]) => void
  onFinished?: () => void
}) {
  const commands = useCommands()
  const [open, setOpen] = useState<{ command: Command; initial: Values } | null>(null)

  const opener: Opener | undefined =
    commands.state === 'loaded'
      ? (api, provider) => {
          const c = commandByApi(commands.commands, api)
          if (c) setOpen({ command: c, initial: providerPreset(c, provider) })
        }
      : undefined
  const has = (api: string) => commands.state === 'loaded' && commandByApi(commands.commands, api) !== undefined
  // Without a Runner the guide leads; the host and the providers still
  // show below it. A host that could not be read is not without one.
  const worker = onWorkerPath(data)
  const none = noRunner(data)

  return (
    <>
      <CommandsNote commands={commands} />
      {none && (
        <NoRunnerGuide
          host={data.host}
          open={has('runner-add') ? opener : undefined}
          setup={has('setup') ? opener : undefined}
          error={worker ? undefined : data.host.runners.error}
        />
      )}
      {worker ? (
        <WorkerSections data={data} open={opener} has={has} />
      ) : (
        <EarlierSections data={data} onChanged={onChanged} open={opener} has={has} runnersError={!none} />
      )}
      <SetupCard open={has('setup') ? opener : undefined} />
      {open && (
        <OperationDialog
          key={open.command.path}
          command={open.command}
          initial={open.initial}
          open
          onOpenChange={(o) => !o && setOpen(null)}
          onFinished={onFinished}
        />
      )}
    </>
  )
}

function CommandsNote({ commands }: { commands: CommandsState }) {
  if (commands.state !== 'failed') return null
  return (
    <Note tone="danger" data-note="commands-error">
      Commands could not be read: {commands.error.code}: {commands.error.message}
    </Note>
  )
}

// EarlierSections reads the Actions runners' activity for the earlier
// path's sections; the Worker path never reads it.
function EarlierSections(props: Omit<Parameters<typeof RunnerSections>[0], 'activity'>) {
  const activity = useActivity(props.data)
  return <RunnerSections {...props} activity={activity} />
}

// RunnerSections is the host card and one section per provider. runnersError
// is false when the guide already shows the runners error.
function RunnerSections({
  data,
  onChanged,
  open,
  has,
  runnersError,
  activity,
}: {
  data: PersonView
  onChanged: (changes: Change[]) => void
  open?: Opener
  has: (api: string) => boolean
  runnersError: boolean
  activity: ActivityView
}) {
  const host = data.host
  const now = useNow()
  const groups = slotsByProvider(host)
  const providers: ProviderReport[] = [...(host.providers ?? [])]
  // A provider that only a slot names still gets its section.
  for (const p of groups.keys()) {
    if (!providers.some((x) => x.provider === p)) providers.push({ provider: p, loggedIn: false })
  }
  const { error, githubError, githubNeedsAdmin, repo } = host.runners
  const act = activity.tiles
  const slots = host.runners.runners ?? []
  return (
    <>
      <HostCard host={host} activity={act} now={now} />
      {runnersError && error && <Note tone="warning">Runners could not be read: {error.code}: {error.message}</Note>}
      {githubError && (
        <Note tone="warning" data-note="github-error">
          GitHub&apos;s Runner list could not be read; the local state is shown. {githubError.code}: {githubError.message}
        </Note>
      )}
      {!githubError && githubNeedsAdmin && (
        <Note tone="info" data-note="local-state">
          Online and offline come from this host&apos;s Runner services: GitHub&apos;s Runner list needs admin of {repo ?? 'the repository'}.
        </Note>
      )}
      {providers.map((p) => (
        <ProviderSection
          key={p.provider}
          provider={p}
          slots={groups.get(p.provider) ?? []}
          githubError={githubError}
          needsAdmin={!!githubNeedsAdmin}
          activity={act}
          data={data}
          onChanged={onChanged}
          now={now}
          open={open}
          has={has}
        />
      ))}
      {slots.length > 0 && <BusyTimeline slots={slots} activity={activity.timeline} />}
    </>
  )
}

function OpenButton({
  api,
  provider,
  open,
  has,
  icon: I,
  children,
}: {
  api: string
  provider: string
  open?: Opener
  has: (api: string) => boolean
  icon: LucideIcon
  children: ReactNode
}) {
  return (
    <Button
      variant="outline"
      size="sm"
      disabled={!open || !has(api)}
      onClick={() => open?.(api, provider)}
      data-open={api}
      className="flex-1 sm:flex-none"
    >
      <I aria-hidden="true" />
      {children}
    </Button>
  )
}

function ProviderSection({
  provider,
  slots,
  githubError,
  needsAdmin,
  activity,
  data,
  onChanged,
  now,
  open,
  has,
}: {
  provider: ProviderReport
  slots: RunnerState[]
  githubError?: ApiError
  needsAdmin: boolean
  activity?: Activity
  data: PersonView
  onChanged: (changes: Change[]) => void
  now: number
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
              <Tag
                slot="login"
                icon={KeyRound}
                label={provider.loggedIn ? { text: 'Logged in', tone: 'success' } : { text: 'Not logged in', tone: 'warning' }}
              />
            )}
          </div>
        </div>
        <div className="flex w-full flex-wrap gap-2 sm:w-auto">
          <OpenButton api="login" provider={p} open={open} has={has} icon={LogIn}>
            Log in…
          </OpenButton>
          <OpenButton api="runner-add" provider={p} open={open} has={has} icon={Plus}>
            Add Runners…
          </OpenButton>
          <OpenButton api="runner-remove" provider={p} open={open} has={has} icon={Minus}>
            Remove Runners…
          </OpenButton>
        </div>
      </CardHeader>
      <CardContent className="px-4 sm:px-6">
        {slots.length === 0 ? (
          <p className="text-sm text-muted-foreground">No Runners of {p} on this host.</p>
        ) : (
          <ul aria-label={`${providerTitle(p)} Runners`} className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {slots.map((s) => {
              const current = activity?.runners.find((r) => r.slot === s.slot)?.current
              return (
                <RunnerTile
                  key={s.slot}
                  slot={s}
                  current={current}
                  issue={busyIssue(data, activity?.repo, current)}
                  onChanged={onChanged}
                  githubError={githubError}
                  needsAdmin={needsAdmin}
                  activityRead={!!activity && !activity.jobsError}
                  now={now}
                />
              )
            })}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}

// SetupCard opens setup, which creates the account's Nibfin App and deploys
// its Nibfin Worker; a run again repairs only what is missing. open is
// undefined until the command schema lists setup.
function SetupCard({ open }: { open?: Opener }) {
  return (
    <Card className="gap-4 border-border-subtle py-4" data-card="setup">
      <CardHeader className="flex flex-col gap-3 px-4 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between sm:px-6">
        <div className="flex min-w-0 flex-col gap-1.5">
          <CardTitle>
            <h2 className="flex items-center gap-2 text-base">
              <CloudCog aria-hidden="true" className="size-5 shrink-0" />
              Nibfin App and Worker
            </h2>
          </CardTitle>
          <CardDescription className="break-words">
            Create your Nibfin App on GitHub and deploy its Worker to your Cloudflare account. Running it again fixes only what is
            missing; each run asks for one Cloudflare approval.
          </CardDescription>
        </div>
        <div className="flex w-full flex-wrap gap-2 sm:w-auto">
          <Button
            variant="outline"
            size="sm"
            disabled={!open}
            onClick={() => open?.('setup', '')}
            data-open="setup"
            className="flex-1 sm:flex-none"
          >
            <CloudCog aria-hidden="true" />
            Set up…
          </Button>
        </div>
      </CardHeader>
    </Card>
  )
}

// NoRunnerGuide guides setup, runner add and init when this host has no
// Runner yet (Proposal R9.18); Set up… opens setup and Add Runners… opens
// runner add per provider. error is why the earlier path's Runners could
// not be read.
function NoRunnerGuide({ host, open, setup, error }: { host: HostReport; open?: Opener; setup?: Opener; error?: ApiError }) {
  const providers = (host.providers ?? []).map((p) => p.provider)
  const list = providers.length > 0 ? providers : ['claude', 'codex']
  return (
    <Card className="border-border-subtle" data-guide="no-runner">
      <CardHeader>
        <CardTitle>
          <h2 className="flex items-center gap-2 text-base">
            <Server aria-hidden="true" className="size-5 shrink-0" />
            This host has no Runner yet
          </h2>
        </CardTitle>
        <CardDescription>Nibfin runs its work on Runners on this host. Set them up in three steps.</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {error && (
          <Note tone="warning">
            {error.code}: {error.message}
          </Note>
        )}
        <ol className="flex flex-col gap-4">
          <Step n={1}>
            <p>
              Run <code className={code}>gh nibfin setup</code> once for your account: it creates your Nibfin App and deploys its Worker.
            </p>
            <p className="text-sm text-muted-foreground">Already done? Go on with step 2.</p>
            {setup && (
              <div className="flex flex-wrap gap-2 pt-1">
                <Button variant="outline" size="sm" onClick={() => setup('setup', '')} data-open="setup" data-guide-open="setup">
                  <CloudCog aria-hidden="true" />
                  Set up…
                </Button>
              </div>
            )}
          </Step>
          <Step n={2}>
            <p>
              Run <code className={code}>gh nibfin runner add &lt;claude|codex&gt;</code> in the repository the Runners
              should serve.
            </p>
            <p className="text-sm text-muted-foreground">It also completes Runners an interrupted add left.</p>
            {open && (
              <div className="flex flex-wrap gap-2 pt-1">
                {list.map((p) => (
                  <Button key={p} variant="outline" size="sm" onClick={() => open('runner-add', p)} data-open="runner-add" data-provider-open={p}>
                    <Plus aria-hidden="true" />
                    Add {providerTitle(p)} Runners…
                  </Button>
                ))}
              </div>
            )}
          </Step>
          <Step n={3}>
            <p>
              Run <code className={code}>gh nibfin init</code> in each repository that should use Nibfin.
            </p>
          </Step>
        </ol>
      </CardContent>
    </Card>
  )
}

function Step({ n, children }: { n: number; children: ReactNode }) {
  return (
    <li className="flex items-start gap-3">
      <span
        aria-hidden="true"
        className="flex size-7 shrink-0 items-center justify-center rounded-full border border-border bg-muted text-sm font-semibold"
      >
        {n}
      </span>
      <div className="flex min-w-0 flex-col gap-1 pt-0.5">{children}</div>
    </li>
  )
}
