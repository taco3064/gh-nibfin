import { TriangleAlert } from 'lucide-react'

import { trendBarPercent, trendDay } from '@/app/lib/summary'
import { cn } from '@/lib/utils'

export interface TrendBarDay {
  date: string
  // total is null when the count was not read.
  total: number | null
  // segments stack a day's bar bottom-up; without any the bar is one piece.
  segments?: { key: string; count: number }[]
  incomplete?: boolean
  // label is the day's one sentence for screen readers.
  label: string
}

export interface TrendBarsProps {
  days: TrendBarDay[]
  // today is the date marked as today, if the period holds it.
  today?: string
  segmentClass?: (key: string) => string
  // onActive makes each day a button and reports the hovered or focused one.
  onActive?: (date: string | undefined) => void
}

// TrendBars draws one column per day in a full-width row, oldest first; the
// highest day fills the plot height. Each day's count and date stay as text
// above and below its bar, and one sentence per day is read by screen
// readers. A day not read completely carries a mark and a dashed baseline.
// Bars grow in under motion-safe only; with reduced motion they show at their
// final height.
export function TrendBars({ days, today, segmentClass, onActive }: TrendBarsProps) {
  const max = Math.max(0, ...days.map((d) => d.total ?? 0))
  // More than a week has to fit a phone without scrolling sideways.
  const dense = days.length > 7
  const marked = days.some((d) => d.incomplete)
  return (
    <ol
      className={cn('m-0 grid list-none p-0', dense ? 'gap-0.5 sm:gap-1.5' : 'gap-1.5 sm:gap-3')}
      style={{ gridTemplateColumns: `repeat(${days.length}, minmax(0, 1fr))` }}
    >
      {days.map((d) => {
        const day = trendDay(d.date)
        const pct = trendBarPercent(d.total ?? 0, max)
        const isToday = d.date === today
        const segments = d.segments?.filter((s) => s.count > 0) ?? []
        const column = 'flex w-full min-w-0 flex-col items-center gap-1'
        const content = (
          <>
            <span className="sr-only">{d.label}</span>
            <span aria-hidden="true" className={cn('font-semibold tabular-nums text-foreground', dense ? 'text-[0.625rem] sm:text-xs' : 'text-xs')}>
              {d.total ?? '–'}
            </span>
            <span aria-hidden="true" className={cn('flex h-32 w-full max-w-16 items-end border-b border-border sm:h-40', d.incomplete && 'border-b-2 border-dashed')}>
              {pct > 0 && (
                <span
                  data-slot="trend-bar"
                  className={cn(
                    'w-full origin-bottom rounded-t-sm motion-safe:animate-grow',
                    segments.length > 0 ? 'flex flex-col-reverse gap-px overflow-hidden' : 'block bg-primary',
                  )}
                  style={{ height: `${pct}%` }}
                >
                  {segments.map((s) => (
                    <span key={s.key} data-segment={s.key} className={cn('block min-h-px', segmentClass?.(s.key))} style={{ flexGrow: s.count, flexBasis: 0 }} />
                  ))}
                </span>
              )}
            </span>
            <span aria-hidden="true" className="flex flex-col items-center text-[0.6875rem] leading-tight text-muted-foreground">
              <span className={isToday ? 'font-semibold text-foreground' : undefined}>
                {dense ? (
                  <>
                    <span className="sm:hidden">{day.weekday.slice(0, 1)}</span>
                    <span className="hidden sm:inline">{day.weekday}</span>
                  </>
                ) : (
                  day.weekday
                )}
              </span>
              <span className="tabular-nums">{day.day}</span>
            </span>
            {marked && (
              <span aria-hidden="true" className="flex h-3 items-center text-warning">
                {d.incomplete && <TriangleAlert data-slot="trend-incomplete" className="size-3" />}
              </span>
            )}
          </>
        )
        return (
          <li key={d.date} className={column} data-slot="trend-day" data-date={d.date} data-value={d.total ?? ''}>
            {onActive ? (
              <button
                type="button"
                className={cn(column, 'cursor-default rounded-sm hover:bg-muted focus-visible:outline-offset-0')}
                onMouseEnter={() => onActive(d.date)}
                onMouseLeave={() => onActive(undefined)}
                onFocus={() => onActive(d.date)}
                onBlur={() => onActive(undefined)}
                onClick={() => onActive(d.date)}
              >
                {content}
              </button>
            ) : (
              content
            )}
          </li>
        )
      })}
    </ol>
  )
}
