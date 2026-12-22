// The delivered-trend card (Proposal R14.29): the period total and one bar
// per day stacked by repository, looking like the Live page's delivered
// trend. It has no fixed height and nothing scrolls, so the frame follows it.

import { useState } from 'react'
import { CircleCheckBig } from 'lucide-react'

import { RollingNumber } from '@/app/components/live/RollingNumber'
import { TrendBars } from '@/app/components/live/TrendBars'
import { trendDay } from '@/app/lib/summary'
import { useCardText, type CardText } from '@/lib/card-text'
import { cn } from '@/lib/utils'

import { daySentence, periodLabel, repoWords, type DeliveredData, type DeliveredDay } from './delivered'

const card = 'min-w-0 rounded-lg border border-border-subtle bg-card text-card-foreground'

const colors: Record<string, string> = {
  1: 'bg-series-1',
  2: 'bg-series-2',
  3: 'bg-series-3',
  4: 'bg-series-4',
  5: 'bg-series-5',
  6: 'bg-series-6',
}

// DeliveredPeriod is the header's period and time zone.
export function DeliveredPeriod({ data }: { data: DeliveredData }) {
  const words = [periodLabel(data), data.timeZone].filter(Boolean).join(' · ')
  if (!words) return null
  return (
    <span data-slot="delivered-period" className="text-xs break-words text-muted-foreground">
      {words}
    </span>
  )
}

function detail(day: DeliveredDay, text: CardText): string {
  if (day.total === null) return repoWords(day) || text.t('delivered.notRead')
  if (repoWords(day)) return repoWords(day)
  return day.total === 0 ? text.t('delivered.none') : text.t('delivered.noRepos', { count: day.total })
}

export function DeliveredCard({ data }: { data: DeliveredData }) {
  const text = useCardText()
  const { t } = text
  const [active, setActive] = useState<string>()
  const { days, legend, today } = data
  const shown = days?.find((d) => d.date === active) ?? days?.at(-1)
  const period = periodLabel(data)
  return (
    <section data-card="delivered" className="flex flex-col gap-3">
      <div>
        <h2 className="text-base font-semibold break-words">{period ? t('delivered.titleOf', { period }) : t('delivered.title')}</h2>
        <p data-slot="delivered-scope" className="text-sm break-all text-muted-foreground">
          {data.scope}
        </p>
      </div>
      <dl className="m-0">
        <div className={cn(card, 'flex flex-col gap-2 p-4')} data-slot="delivered-total">
          <dt className="flex items-center gap-2 text-sm text-muted-foreground">
            <CircleCheckBig aria-hidden="true" className="size-4 shrink-0" />
            {t('delivered.title')}
          </dt>
          <dd className="m-0 min-w-0">
            <RollingNumber value={data.total} className="font-heading text-4xl font-semibold tracking-tight sm:text-5xl" />
          </dd>
        </div>
      </dl>
      {days && days.length > 0 && (
        <div className={cn(card, 'flex flex-col gap-3 p-2 sm:p-4')}>
          <TrendBars
            days={days.map((d) => ({
              date: d.date,
              total: d.total,
              segments: d.segments,
              incomplete: d.incomplete,
              label: daySentence(d, d.date === today, text),
            }))}
            today={today}
            segmentClass={(key) => colors[key]}
            onActive={setActive}
          />
          {shown && (
            // Each day's sentence already says this to screen readers.
            <p aria-hidden="true" data-slot="delivered-detail" className="text-xs break-words text-muted-foreground">
              <span className="font-semibold text-foreground">{trendDay(shown.date).long}</span>: {detail(shown, text)}
            </p>
          )}
          {legend.length > 0 && (
            <ul aria-label={t('delivered.legend')} data-slot="delivered-legend" className="m-0 flex list-none flex-wrap gap-x-3 gap-y-1 p-0 text-xs text-muted-foreground">
              {legend.map((r) => (
                <li key={r.color} className="flex min-w-0 items-center gap-1">
                  <span aria-hidden="true" className={cn('size-2 shrink-0 rounded-full', colors[r.color])} />
                  <span className="min-w-0 break-all">{r.label}</span>
                  <span className="font-semibold text-foreground tabular-nums">{r.total}</span>
                </li>
              ))}
            </ul>
          )}
          {days.some((d) => d.incomplete) && (
            <p data-slot="delivered-incomplete" className="text-xs text-muted-foreground">
              {t('delivered.incomplete')}
            </p>
          )}
        </div>
      )}
    </section>
  )
}
