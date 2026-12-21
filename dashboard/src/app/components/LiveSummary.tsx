import { ArrowRight } from 'lucide-react'

import { Note } from '@/components/shell/note'

import { useLiveFeed } from '@/app/lib/live-feed'
import { liveUrl } from '@/app/lib/live-url'
import { showcaseStart, sinceLabel } from '@/app/lib/summary'
import { LiveStatus } from '@/app/components/live/LiveStatus'
import { RollingNumber } from '@/app/components/live/RollingNumber'

function Count({ label, value, slot }: { label: string; value: number | null; slot: string }) {
  return (
    <div className="flex items-baseline gap-2" data-slot={slot}>
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className="m-0">
        <RollingNumber value={value} className="font-heading text-2xl font-semibold tracking-tight" />
      </dd>
    </div>
  )
}

/**
 * The Home page's live row: the Worker stream's connection and freshness, the
 * two Summary counts and a link to the Live page.
 */
export function LiveSummary() {
  const feed = useLiveFeed(liveUrl)
  const summary = feed.data?.summary
  return (
    <div className="not-content flex flex-wrap items-center gap-x-6 gap-y-2 rounded-lg border border-border-subtle bg-card px-4 py-3 text-card-foreground [&_p]:m-0" data-slot="live-summary">
      <LiveStatus feed={feed} />
      <dl className="m-0 flex flex-wrap gap-x-6 gap-y-1">
        <Count label={`Issues since ${sinceLabel(summary?.since ?? showcaseStart)}`} value={summary?.created ?? null} slot="summary-created" />
        <Count label="Delivered automatically" value={summary?.delivered ?? null} slot="summary-delivered" />
      </dl>
      <a href={`${import.meta.env.BASE_URL.replace(/\/?$/, '/')}live/`} className="inline-flex items-center gap-1 rounded-sm font-medium text-link underline-offset-4 hover:underline">
        See the live view
        <ArrowRight aria-hidden="true" className="size-4" />
      </a>
      {summary?.error && (
        <Note tone="warning" data-note="summary-error">
          Summary could not be read: {summary.error.code}: {summary.error.message}
        </Note>
      )}
    </div>
  )
}
