import type { TrendDay } from '@/worker/messages'
import { trendDayText, trendTotal } from '@/app/lib/summary'
import { TrendBars } from './TrendBars'

// DeliveredTrend draws the delivered count of each of the last 7 Taipei
// days, today last.
export function DeliveredTrend({ days }: { days: TrendDay[] }) {
  const total = trendTotal(days)
  const today = days.at(-1)?.date
  return (
    <figure className="m-0 flex min-w-0 flex-col gap-3" data-slot="delivered-trend">
      <figcaption className="text-sm text-muted-foreground">
        Delivered per day, last 7 days <span className="whitespace-nowrap">({total} in total)</span>
      </figcaption>
      <TrendBars
        days={days.map((d) => ({ date: d.date, total: d.delivered, label: `${trendDayText(d)}${d.date === today ? ' (today)' : ''}` }))}
        today={today}
      />
    </figure>
  )
}
