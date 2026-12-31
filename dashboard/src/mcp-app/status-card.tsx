// The status card (Proposal R14.19): the numbers the opening tool returned
// and, for yourself or one repository, the Issues that need you and the paused
// ones, or for the stations their running and queued jobs. For yourself it also lists your
// manual Issues, the ones only a person can do.

import { useEffect, useRef, type Ref } from 'react'
import { ChevronRight, CircleCheck, CircleDashed, PencilRuler, Rocket } from 'lucide-react'

import { tones } from '@/components/issue/tones'
import { StackedBar } from '@/components/person/stacked-bar'
import { Badge } from '@/components/ui/badge'
import { stageWord, useCardText, type CardText } from '@/lib/card-text'

import type { WorkerJob } from '@/lib/status'

import { maxRows, needLabel, type CardData, type CardIssue, type CardScope } from './cards'
import { jobWords } from './job-words'
import { ManualSection } from './manual-section'
import { rowClass } from './row'

export function scopeTitle(scope: CardScope, text: CardText): string {
  if (scope.kind === 'repo') return scope.repo
  if (scope.kind === 'hosts') return scope.owner ? text.t('status.hostsOf', { owner: scope.owner }) : text.t('status.hosts')
  return scope.kind === 'person' && scope.user ? text.t('status.personOf', { user: scope.user }) : text.t('status.person')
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
  const { t } = useCardText()
  const { stages, stations, queued } = data
  return (
    <>
      {(stages || stations || queued !== undefined) && (
        <dl className="m-0 grid grid-cols-[repeat(auto-fit,minmax(7rem,1fr))] gap-2">
          {stages && <Figure slot="open" term={t('status.open')} value={String(stages.open)} />}
          {stations && <Figure slot="stations" term={t('status.busy')} value={t('status.busyValue', { busy: stations.busy, total: stations.total })} />}
          {queued !== undefined && <Figure slot="queued" term={t('status.queued')} value={String(queued)} />}
        </dl>
      )}
      <Sharing data={data} />
      {stages && (
        <StackedBar
          label={t('status.byStage')}
          segments={[
            { key: 'shape', label: t('stage.shape'), count: stages.shape, className: 'bg-info', icon: PencilRuler },
            { key: 'deliver', label: t('stage.deliver'), count: stages.deliver, className: 'bg-primary', icon: Rocket },
            ...(stages.done > 0 ? [{ key: 'done', label: t('stage.done'), count: stages.done, className: 'bg-success', icon: CircleCheck }] : []),
            ...(stages.other > 0 ? [{ key: 'other', label: t('status.other'), count: stages.other, className: 'bg-muted-foreground', icon: CircleDashed }] : []),
          ]}
        />
      )}
    </>
  )
}

// Sharing says that another account shares some of the places counted above,
// and for the stations card names each such station with its job limit.
function Sharing({ data }: { data: CardData }) {
  const { t } = useCardText()
  if (!data.sharing) return null
  const stations = data.scope.kind === 'hosts' ? data.sharing.stations : []
  const rows = stations.slice(0, maxRows)
  const more = stations.length - rows.length
  if (!data.stations && rows.length === 0) return null
  return (
    <div data-slot="sharing" className="flex min-w-0 flex-col gap-1 text-sm break-words text-muted-foreground">
      {data.stations && <p data-slot="shared-places">{t('status.sharedPlaces')}</p>}
      {rows.length > 0 && (
        <ul className="m-0 flex list-none flex-col gap-1 p-0">
          {rows.map((s, i) => (
            <li key={i} data-slot="shared-station" className="break-words [overflow-wrap:anywhere]">
              {s.limit === undefined ? t('status.sharedStationNoLimit', { station: s.name }) : t('status.sharedStation', { station: s.name, limit: s.limit })}
            </li>
          ))}
        </ul>
      )}
      {more > 0 && <p data-slot="more-stations">{t('status.moreStations', { count: more })}</p>}
    </div>
  )
}

// IssueSection lists the rows of one group under the group's full number; the
// Issues of the group without a row are counted below them.
function IssueSection({
  slot,
  name,
  heading,
  total,
  rows,
  person,
  onOpen,
  returned,
  focus,
}: {
  slot: 'needs' | 'paused'
  name: string
  heading: string
  total: number
  rows: CardIssue[]
  person: boolean
  onOpen: (url: string) => void
  returned: Ref<HTMLButtonElement>
  focus?: string
}) {
  const text = useCardText()
  const more = total - rows.length
  return (
    <section aria-label={name} data-slot={slot} className="flex flex-col gap-2">
      <h3 className="text-sm font-semibold break-words">{heading}</h3>
      {rows.length > 0 && (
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
                      {needLabel(r.need!, text)}
                    </Badge>
                    {person && <span className="text-xs break-all text-muted-foreground">{r.repo}</span>}
                  </span>
                </span>
                <ChevronRight aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
              </button>
            </li>
          ))}
        </ul>
      )}
      {more > 0 && (
        <p data-slot="more" className="text-sm text-muted-foreground">
          {text.t('status.moreIssues', { count: more })}
        </p>
      )}
    </section>
  )
}

// NoNeeds says that no Issue needs the user. Above a list of manual Issues
// that would be wrong, so it says nothing then.
function NoNeeds({ data }: { data: CardData }) {
  const { t } = useCardText()
  if (data.manual?.issues.length) return null
  return (
    <p data-slot="no-needs" className="text-sm text-muted-foreground">
      {data.complete && data.manual?.complete !== false ? t('status.noNeeds') : t('status.noNeedsRead')}
    </p>
  )
}

function IssueSections({ data, onOpen, focus }: { data: CardData; onOpen: (url: string) => void; focus?: string }) {
  const { t } = useCardText()
  const returned = useRef<HTMLButtonElement>(null)
  // Back from an Issue card returns the focus to its row.
  useEffect(() => {
    returned.current?.focus()
  }, [])
  // The two sections share the rows, those that need the user first.
  const needs = data.needs.slice(0, maxRows)
  const shared = { person: data.scope.kind === 'person', onOpen, returned, focus }
  return (
    <>
      {data.needs.length > 0 ? (
        <IssueSection slot="needs" name={t('status.needs')} heading={t('status.needsCount', { count: data.needs.length })} total={data.needs.length} rows={needs} {...shared} />
      ) : (
        <NoNeeds data={data} />
      )}
      {data.paused.length > 0 && (
        <IssueSection
          slot="paused"
          name={t('need.paused')}
          heading={t('status.pausedCount', { count: data.paused.length })}
          total={data.paused.length}
          rows={data.paused.slice(0, maxRows - needs.length)}
          {...shared}
        />
      )}
    </>
  )
}

function JobRows({ jobs }: { jobs: WorkerJob[] }) {
  const text = useCardText()
  const { t } = text
  const rows = jobs.slice(0, maxRows)
  const more = jobs.length - rows.length
  if (rows.length === 0) {
    return (
      <p data-slot="no-jobs" className="text-sm text-muted-foreground">
        {t('status.noJobs')}
      </p>
    )
  }
  return (
    <section aria-label={t('status.jobs')} data-slot="jobs" className="flex flex-col gap-2">
      <h3 className="text-sm font-semibold">{t('status.jobsCount', { count: jobs.length })}</h3>
      <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
        {rows.map((j, i) => (
          <li key={i} data-job={j.state} className="flex min-w-0 flex-col gap-1 rounded-md border border-border-subtle px-3 py-2 text-sm">
            <span className="font-medium break-all">{`${j.repo}${j.issue === undefined ? '' : `#${j.issue}`} · ${stageWord(text, j.stage)}`}</span>
            <span className="flex">
              <Badge variant="outline" className={`${j.state === 'running' ? tones.info : tones.neutral} whitespace-normal`}>
                {jobWords(j, text)}
              </Badge>
            </span>
          </li>
        ))}
      </ul>
      {more > 0 && <p data-slot="more" className="text-sm text-muted-foreground">{t('status.moreJobs', { count: more })}</p>}
    </section>
  )
}

export function StatusCard({ data, onOpen, focus }: { data: CardData; onOpen: (url: string) => void; focus?: string }) {
  const text = useCardText()
  const { scope } = data
  // When no Issue was read, the notes say why; an empty list would not.
  const listIssues = data.complete || data.issues.length > 0
  return (
    <section data-card="status" data-scope={scope.kind} className="flex flex-col gap-3">
      <h2 className="text-base font-semibold break-words">{scopeTitle(scope, text)}</h2>
      <Numbers data={data} />
      {scope.kind === 'hosts' ? data.jobs && <JobRows jobs={data.jobs} /> : listIssues && <IssueSections data={data} onOpen={onOpen} focus={focus} />}
      {scope.kind === 'person' && !!data.manual?.issues.length && <ManualSection issues={data.manual.issues} />}
    </section>
  )
}
