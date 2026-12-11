import { useState, type ReactNode } from 'react'
import { CloudCog, Plus, Server } from 'lucide-react'

import { OperationDialog } from '@/components/operation'
import { Note } from '@/components/shell/note'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { commandByApi } from '@/lib/commands'
import { useLocalData } from '@/lib/data-source'
import { providerTitle } from '@/lib/login'
import type { Command, Values } from '@/lib/operation'
import { providerPreset } from '@/lib/runner'
import { noStation } from '@/lib/shell'
import type { HostReport, PersonView } from '@/lib/status'
import { useCommands, type CommandsState } from '@/lib/use-commands'

import { WorkerSections, type Opener } from './worker-sections'

const code = 'rounded-sm bg-[var(--nf-code-bg)] px-1.5 py-0.5 font-mono text-[0.85em] break-words text-[var(--nf-code)]'

// StationView shows this machine's station state from nibfin-host and the Nibfin
// Worker (WorkerSections). It opens station add, station remove, login, setup,
// upgrade and the Worker's station commands in the operation dialog. onFinished reads the status again
// after a dialog that applied something.
export function StationView({ data, onFinished }: { data: PersonView; onFinished?: () => void }) {
  const commands = useCommands()
  const [open, setOpen] = useState<{ command: Command; initial: Values } | null>(null)

  const opener: Opener | undefined =
    commands.state === 'loaded'
      ? (api, preset) => {
          const c = commandByApi(commands.commands, api)
          if (c) setOpen({ command: c, initial: typeof preset === 'string' ? providerPreset(c, preset) : preset })
        }
      : undefined
  const has = (api: string) => commands.state === 'loaded' && commandByApi(commands.commands, api) !== undefined
  // Without a station the guide leads; the host and the providers still
  // show below it. A host that could not be read is not without one.
  // A source without local data has no machine, so no guide for it.
  const none = useLocalData() && noStation(data)

  return (
    <>
      <CommandsNote commands={commands} />
      {none && (
        <NoStationGuide
          host={data.host}
          open={has('station-add') ? opener : undefined}
          setup={has('setup') ? opener : undefined}
        />
      )}
      <WorkerSections data={data} open={opener} has={has} />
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

// SetupCard opens setup, which installs the Nibfin App on the account or an
// organization; a run again only reports an installed App. open is undefined
// until the command schema lists setup.
function SetupCard({ open }: { open?: Opener }) {
  return (
    <Card className="gap-4 border-border-subtle py-4" data-card="setup">
      <CardHeader className="flex flex-col gap-3 px-4 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between sm:px-6">
        <div className="flex min-w-0 flex-col gap-1.5">
          <CardTitle>
            <h2 className="flex items-center gap-2 text-base">
              <CloudCog aria-hidden="true" className="size-5 shrink-0" />
              Nibfin App
            </h2>
          </CardTitle>
          <CardDescription className="break-words">
            Install the Nibfin App on your account or organization and choose the repositories it covers. Running it again only reports
            what is installed.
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

// NoStationGuide guides setup, station add and init when this machine has no
// station yet (Proposal R9.18); Set up… opens setup and Add Claude… and Add
// Codex… open station add for that provider.
function NoStationGuide({ host, open, setup }: { host: HostReport; open?: Opener; setup?: Opener }) {
  const providers = (host.providers ?? []).map((p) => p.provider)
  const list = providers.length > 0 ? providers : ['claude', 'codex']
  return (
    <Card className="border-border-subtle" data-guide="no-station">
      <CardHeader>
        <CardTitle>
          <h2 className="flex items-center gap-2 text-base">
            <Server aria-hidden="true" className="size-5 shrink-0" />
            This machine has no station yet
          </h2>
        </CardTitle>
        <CardDescription>Nibfin runs its work on your station on this machine. Set it up in three steps.</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <ol className="flex flex-col gap-4">
          <Step n={1}>
            <p>
              Run <code className={code}>gh nibfin setup</code> once: it installs the Nibfin App on your account or organization.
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
              Run <code className={code}>gh nibfin station add &lt;claude|codex&gt;</code> to add a provider to this
              machine&apos;s station.
            </p>
            <p className="text-sm text-muted-foreground">The first run installs nibfin-host and registers this station with the Nibfin Worker.</p>
            {open && (
              <div className="flex flex-wrap gap-2 pt-1">
                {list.map((p) => (
                  <Button key={p} variant="outline" size="sm" onClick={() => open('station-add', p)} data-open="station-add" data-provider-open={p}>
                    <Plus aria-hidden="true" />
                    Add {providerTitle(p)}…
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
