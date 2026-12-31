import { useId, type ReactNode } from 'react'
import {
  CircleAlert,
  CircleCheck,
  CircleDashed,
  CircleDot,
  CircleHelp,
  CircleX,
  Hand,
  History,
  ListChecks,
  LoaderCircle,
  PencilRuler,
  Rocket,
  Server,
  type LucideIcon,
} from 'lucide-react'

import { SectionLoading } from '@/components/shell/section-loading'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { Toggle } from '@/components/ui/toggle'
import { useLocalData } from '@/lib/data-source'
import { runBucketLabels } from '@/lib/issue'
import { useLoading } from '@/lib/loading-context'
import { localStation, sharedPlacesWords, sharesStationPlaces } from '@/lib/nibfin'
import { needsYouCount, pausedCount, repairingCount, runCounts, stageCounts, type IssueFilter } from '@/lib/person'
import { gib, memoryView, usedFraction } from '@/lib/runner'
import type { ApiError, PersonView } from '@/lib/status'

import { StackedBar } from './stacked-bar'

export interface SummaryTilesProps {
  // data is the unfiltered read; the counts never follow the filter.
  data: PersonView
  // filter is the group the list is limited to, or null for all Issues.
  filter: IssueFilter | null
  onFilter: (filter: IssueFilter | null) => void
  // onShowStation opens the Station view; without it the Station tile only
  // says that this machine has no station.
  onShowStation?: () => void
}

// SummaryTiles heads the person view: the listed Issues by stage, those that
// wait for the person and the paused ones, their runs' conclusions and this
// machine's station. Each tile shows its own loading or error state.
export function SummaryTiles({ data, filter, onFilter, onShowStation }: SummaryTilesProps) {
  // The station tile is this machine's: a source without local data has none.
  const local = useLocalData()
  return (
    <div role="group" aria-label="Summary" className={`grid grid-cols-2 gap-3 ${local ? 'lg:grid-cols-4' : 'lg:grid-cols-3'}`} data-slot="summary">
      <IssuesTile data={data} />
      <NeedsYouTile data={data} filter={filter} onFilter={onFilter} />
      <RunsTile data={data} />
      {local && <StationTile data={data} onShowStation={onShowStation} />}
    </div>
  )
}

function Tile({ title, icon: Icon, tile, children }: { title: string; icon: LucideIcon; tile: string; children: ReactNode }) {
  const id = useId()
  return (
    <Card aria-labelledby={id} role="region" className="min-w-0 gap-3 border-border-subtle py-4" data-tile={tile}>
      <CardHeader className="px-3 sm:px-4">
        <h3 id={id} className="flex min-w-0 items-center gap-1.5 text-sm font-medium text-muted-foreground">
          <Icon aria-hidden="true" className="size-4 shrink-0" />
          <span className="min-w-0 break-words">{title}</span>
        </h3>
      </CardHeader>
      <CardContent className="flex min-w-0 flex-col gap-2 px-3 sm:px-4">{children}</CardContent>
    </Card>
  )
}

function Count({ value, children }: { value: number | string; children?: ReactNode }) {
  return (
    <p className="flex min-w-0 flex-wrap items-baseline gap-x-1.5 break-words" data-slot="tile-count">
      <span className="font-heading text-2xl font-semibold tabular-nums">{value}</span>
      {children && <span className="text-sm text-muted-foreground">{children}</span>}
    </p>
  )
}

const errorText = (e: ApiError) => `${e.code}: ${e.message}`

// TileError is a tile's failed read: a compact alert line with its code.
function TileError({ what, error }: { what: string; error: ApiError }) {
  return (
    <p role="alert" className="flex min-w-0 items-start gap-1.5 text-xs text-danger" data-note="tile-error">
      <CircleAlert aria-hidden="true" className="mt-px size-3.5 shrink-0" />
      <span className="min-w-0 break-words">
        {what} could not be read: {errorText(error)}
      </span>
    </p>
  )
}

function IssuesError({ error }: { error: ApiError }) {
  return <TileError what="Issues" error={error} />
}

function IssuesTile({ data }: { data: PersonView }) {
  const loading = useLoading()
  const c = stageCounts(data)
  return (
    <Tile title="Open Issues" icon={ListChecks} tile="issues">
      {loading.has('repos') ? (
        <SectionLoading label="Reading Issues…" data-loading="repos" />
      ) : data.issuesError ? (
        <IssuesError error={data.issuesError} />
      ) : (
        <>
          <Count value={c.total}>{c.total === 1 ? 'Issue' : 'Issues'}</Count>
          <StackedBar
            label="Open Issues by stage"
            segments={[
              { key: 'shape', label: 'Shape', count: c.shape, className: 'bg-info', icon: PencilRuler },
              { key: 'deliver', label: 'Deliver', count: c.deliver, className: 'bg-primary', icon: Rocket },
              ...(c.other > 0 ? [{ key: 'other', label: 'Other', count: c.other, className: 'bg-muted-foreground', icon: CircleDashed }] : []),
            ]}
          />
          {data.truncated && <p className="text-xs text-warning" data-note="tile-truncated">The list may be incomplete.</p>}
        </>
      )}
    </Tile>
  )
}

function NeedsYouTile({ data, filter, onFilter }: Pick<SummaryTilesProps, 'data' | 'filter' | 'onFilter'>) {
  const loading = useLoading()
  const waiting = needsYouCount(data)
  const paused = pausedCount(data)
  const fixing = repairingCount(data)
  return (
    <Tile title="Needs you" icon={Hand} tile="needs-you">
      {loading.has('repos') ? (
        <SectionLoading label="Reading Issues…" data-loading="repos" />
      ) : data.issuesError ? (
        <IssuesError error={data.issuesError} />
      ) : (
        <>
          <Count value={waiting}>waiting for you</Count>
          <Count value={paused}>paused</Count>
          {fixing > 0 && (
            <p className="text-xs text-muted-foreground" data-note="repairing">
              {`${fixing} repairing not counted: Nibfin is repairing ${fixing === 1 ? 'it' : 'them'} itself.`}
            </p>
          )}
          <FilterToggle name="Show waiting" value="waiting" count={waiting} filter={filter} onFilter={onFilter} none="No Issue waits for you." />
          {/* A waiting Issue may have pause too: it is counted as waiting. */}
          <FilterToggle
            name="Show paused"
            value="paused"
            count={paused}
            filter={filter}
            onFilter={onFilter}
            none={waiting > 0 ? 'No other Issue is paused.' : 'No Issue is paused.'}
          />
        </>
      )}
    </Tile>
  )
}

// FilterToggle turns the list's filter to one group on or off. It is disabled,
// with the reason, while the group is empty and not the one shown.
function FilterToggle({ name, value, count, filter, onFilter, none }: Pick<SummaryTilesProps, 'filter' | 'onFilter'> & { name: string; value: IssueFilter; count: number; none: string }) {
  const pressed = filter === value
  const idle = count === 0 && !pressed
  return (
    <>
      <Toggle
        variant="outline"
        size="sm"
        pressed={pressed}
        onPressedChange={(on) => onFilter(on ? value : null)}
        disabled={idle}
        className="h-auto min-h-8 w-full min-w-0 justify-center py-1 whitespace-normal"
        data-action={`show-${value}`}
      >
        {name}
      </Toggle>
      {idle && (
        <p className="text-xs text-muted-foreground" data-slot="disabled-reason">
          {none}
        </p>
      )}
    </>
  )
}

function RunsTile({ data }: { data: PersonView }) {
  const loading = useLoading()
  const c = runCounts(data)
  return (
    <Tile title="Runs" icon={History} tile="runs">
      {loading.has('repos') || loading.has('runs') || loading.has('jobs') ? (
        <SectionLoading label="Reading runs…" data-loading="runs" />
      ) : data.issuesError ? (
        <IssuesError error={data.issuesError} />
      ) : (
        <>
          <Count value={c.total}>{c.total === 1 ? 'run' : 'runs'}</Count>
          {c.total === 0 && !c.incomplete ? (
            <p className="text-sm text-muted-foreground" data-state="no-runs">
              No runs
            </p>
          ) : (
            <StackedBar
              label="Runs by conclusion"
              segments={[
                { key: 'succeeded', label: 'Succeeded', count: c.succeeded, className: 'bg-success', icon: CircleCheck },
                { key: 'failed', label: 'Failed', count: c.failed, className: 'bg-danger', icon: CircleX },
                { key: 'running', label: 'Running', count: c.running, className: 'bg-info', icon: LoaderCircle },
                ...(c.skipped > 0 ? [{ key: 'skipped', label: runBucketLabels.skipped, count: c.skipped, className: 'bg-muted-foreground', icon: CircleHelp }] : []),
              ]}
            />
          )}
          {c.incomplete && (
            <p className="text-xs text-warning" data-note="runs-incomplete">
              Some runs were not read or were cut short; the counts are a lower bound.
            </p>
          )}
        </>
      )}
    </Tile>
  )
}

// StationTile is the station's concurrent jobs, how many are busy and the use
// of its memory budget (Proposal R9.1). A host that could not be read is unknown with why, never "no
// station".
function StationTile({ data, onShowStation }: { data: PersonView; onShowStation?: () => void }) {
  const loading = useLoading()
  if (loading.has('host')) {
    return (
      <Tile title="Station" icon={Server} tile="station">
        <SectionLoading label="Reading the host…" data-loading="host" />
      </Tile>
    )
  }
  const local = localStation(data)
  return (
    <Tile title="Station" icon={Server} tile="station">
      {local.kind === 'unknown' ? (
        <p className="text-sm break-words text-warning" data-state="unknown">
          Unknown: {local.error ? errorText(local.error) : 'this host could not be read'}
        </p>
      ) : local.kind === 'absent' || local.total === 0 ? (
        <>
          <p className="text-sm" data-state="no-station">
            No station on this machine
          </p>
          {onShowStation && (
            <Button variant="link" size="sm" className="h-auto justify-start p-0 whitespace-normal" onClick={onShowStation} data-action="show-station">
              Set up in Station
            </Button>
          )}
        </>
      ) : (
        <p className="flex flex-wrap items-baseline gap-x-1.5 text-sm text-muted-foreground" data-slot="station-counts">
          <CircleDot aria-hidden="true" className="size-3.5 self-center text-success" />
          <span className="font-heading text-2xl font-semibold text-foreground tabular-nums">{local.total}</span> concurrent {local.total === 1 ? 'job' : 'jobs'} ·{' '}
          <span className="font-semibold text-foreground tabular-nums">{local.busy}</span> busy{!local.online && ' · offline'}
        </p>
      )}
      {local.kind === 'station' && local.total > 0 && sharesStationPlaces(data) && (
        <p className="text-xs break-words text-muted-foreground" data-slot="shared-places">
          {sharedPlacesWords}
        </p>
      )}
      <MemoryUsed data={data} />
    </Tile>
  )
}

// MemoryUsed is the memory in use of the station's budget, as a meter.
function MemoryUsed({ data }: { data: PersonView }) {
  const memory = memoryView(data.host.memory)
  if (memory && 'error' in memory) return <TileError what="Memory" error={memory.error} />
  const f = memory ? usedFraction(memory) : null
  if (!memory || f === null) return <p className="text-xs text-muted-foreground">Memory not read</p>
  const used = Math.round(f * 100)
  return (
    <div className="flex flex-col gap-1.5" data-slot="memory-used">
      <p className="text-xs text-muted-foreground">
        {memory.title} <span className="font-semibold text-foreground tabular-nums">{gib(memory.usedKB)}</span> of {gib(memory.totalKB)} in use
      </p>
      <div
        role="meter"
        aria-label={`${memory.title} in use`}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={used}
        aria-valuetext={`${used}% in use`}
        className="h-2 w-full overflow-hidden rounded-full border border-border bg-muted"
      >
        <div className="h-full rounded-full bg-primary" style={{ width: `${used}%` }} />
      </div>
    </div>
  )
}
