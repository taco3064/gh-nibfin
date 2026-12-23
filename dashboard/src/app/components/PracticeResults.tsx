import { CircleCheckBig, Copy, Hourglass, Percent, Wrench, type LucideIcon } from 'lucide-react'

import { Note } from '@/components/shell/note'
import { useLiveFeed } from '@/app/lib/live-feed'
import { liveUrl } from '@/app/lib/live-url'
import { breakRate, percentText, practiceCounts } from '@/app/lib/practice-results'
import { repoNames, showcaseStart, sinceLabel } from '@/app/lib/summary'
import { LiveStatus } from '@/app/components/live/LiveStatus'
import { RollingNumber } from '@/app/components/live/RollingNumber'

const card = 'min-w-0 rounded-lg border border-border-subtle bg-card p-4 text-card-foreground'

interface StatProps {
  icon: LucideIcon
  label: string
  definition: string
  slot: string
  value: number | null
  text?: string
}

function Stat({ icon: Icon, label, definition, slot, value, text }: StatProps) {
  return (
    <div className={`flex flex-col gap-2 ${card}`} data-slot={slot}>
      <dt className="flex items-center gap-2 text-sm font-medium text-foreground">
        <Icon aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        {label}
      </dt>
      <dd className="m-0 flex min-w-0 flex-col gap-1">
        {text === undefined ? (
          <RollingNumber value={value} className="font-heading text-4xl font-semibold tracking-tight" />
        ) : (
          <span className="font-heading text-4xl font-semibold tracking-tight tabular-nums" data-slot="practice-value">
            {text}
          </span>
        )}
        <span className="text-sm text-muted-foreground">{definition}</span>
      </dd>
    </div>
  )
}

/**
 * Nibfin's own results from the Live data: delivered, the failures it found
 * itself, their share of delivered, what is stuck now, and duplicate
 * failure reports shown apart. Counts a Worker does not send show as not
 * read yet, never as 0.
 */
export function PracticeResults() {
  const feed = useLiveFeed(liveUrl)
  const summary = feed.data?.summary
  const counts = practiceCounts(summary)
  const rate = breakRate(counts.failures, counts.delivered)
  const since = sinceLabel(summary?.since ?? showcaseStart)
  const repos = feed.data?.repos ?? []
  return (
    <div className="not-content flex flex-col gap-3" data-slot="practice-results">
      <LiveStatus feed={feed} />
      <dl className="m-0 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Stat icon={CircleCheckBig} label="Delivered" definition="Issues closed with the delivered label." slot="practice-delivered" value={counts.delivered} />
        <Stat
          icon={Wrench}
          label="Found and fixed by itself"
          definition="Failure reports Nibfin filed itself, closed as fixed. Requests Nibfin Plus opens for website errors, CodeQL alerts, dependency vulnerabilities, dependency updates, language security updates and language version upgrades are not counted, nor the spec updates of its removed Specification sync."
          slot="practice-failures"
          value={counts.failures}
        />
        <Stat icon={Percent} label="Break rate" definition="Found and fixed by itself ÷ delivered." slot="practice-break-rate" value={null} text={percentText(rate)} />
        <Stat icon={Hourglass} label="Stuck now" definition="Open Issues waiting on a person (pending)." slot="practice-stuck" value={counts.stuck} />
      </dl>
      <dl className="m-0" data-slot="practice-duplicates-row">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-dashed border-border-subtle px-4 py-2 text-sm text-muted-foreground" data-slot="practice-duplicates">
          <dt className="flex items-center gap-2 font-medium">
            <Copy aria-hidden="true" className="size-4 shrink-0" />
            Duplicate reports
          </dt>
          <dd className="m-0 flex min-w-0 flex-wrap items-center gap-x-3">
            <RollingNumber value={counts.duplicates} className="font-heading text-xl font-semibold text-foreground" />
            <span>The same failure reported again, closed as not planned. Not counted as failures. The same Plus requests are left out.</span>
          </dd>
        </div>
      </dl>
      <p className="m-0 text-sm text-muted-foreground" data-slot="practice-scope">
        Since {since}
        {repos.length > 0 ? ` across ${repoNames(repos)}` : ''}. These numbers are live and include the failures.
      </p>
      {summary?.error && (
        <Note tone="warning" data-note="summary-error">
          Summary could not be read: {summary.error.code}: {summary.error.message}
        </Note>
      )}
    </div>
  )
}
