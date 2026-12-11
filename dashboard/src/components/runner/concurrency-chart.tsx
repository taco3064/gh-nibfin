import { concurrency, type ConcurrencyStep } from '@/lib/nibfin'
import { clock, hourTicks } from '@/lib/runner'
import type { HostJob, WorkerRecord } from '@/lib/status'
import { cn } from '@/lib/utils'

const jobsWord = (n: number) => (n === 1 ? 'job' : 'jobs')

// outline is the stepped line over the periods in a 1000 × 100 box whose top
// is max jobs.
function outline(steps: ConcurrencyStep[], x: (t: number) => number, max: number): string {
  return steps.map((s, i) => `${i === 0 ? `M ${x(s.from)} ` : 'V '}${100 - (s.count / max) * 100} H ${x(s.to)}`).join(' ')
}

// ConcurrencyChart draws how many of the station's jobs ran at once over the
// window as a stepped area, with the station's current count as a dashed line
// and the peak in words.
export function ConcurrencyChart({
  records,
  running,
  hostName,
  total,
  from,
  to,
}: {
  records: readonly WorkerRecord[]
  running: readonly HostJob[]
  hostName: string | undefined
  total: number
  from: string
  to: string
}) {
  const { steps, peak, peakAt } = concurrency(records, running, hostName, from, to)
  if (peakAt === undefined) {
    return (
      <p className="text-sm text-muted-foreground" data-slot="no-records">
        No job of this station in the last 24 hours.
      </p>
    )
  }
  const start = Date.parse(from)
  const x = (t: number) => ((t - start) / (Date.parse(to) - start)) * 1000
  const max = Math.max(peak, total)
  const ticks = hourTicks(from, to)
  const line = outline(steps, x, max)
  const summary = `Peak ${peak} ${jobsWord(peak)} at once, first at ${clock(peakAt)}.`
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm" data-slot="peak">
        {summary}
        {total > 0 && <span className="text-muted-foreground"> The dashed line is the current count, {total}.</span>}
      </p>
      <div className="grid grid-cols-[1.5rem_1fr] gap-x-2 gap-y-1 text-xs text-muted-foreground tabular-nums">
        <div className="relative h-32" aria-hidden="true">
          <span className="absolute top-0 right-0 -translate-y-1/2">{max}</span>
          {total > 0 && total < max && (
            <span className="absolute right-0 translate-y-1/2" style={{ bottom: `${(total / max) * 100}%` }}>
              {total}
            </span>
          )}
          <span className="absolute right-0 bottom-0 translate-y-1/2">0</span>
        </div>
        <svg
          viewBox="0 0 1000 100"
          preserveAspectRatio="none"
          role="img"
          aria-label={`Jobs running at once in the last 24 hours. ${summary}`}
          data-slot="concurrency"
          className="block h-32 w-full overflow-visible"
        >
          {ticks.map((t) => (
            <line key={t.at} x1={t.x * 1000} x2={t.x * 1000} y1={0} y2={100} strokeWidth={1} vectorEffect="non-scaling-stroke" className="stroke-border-subtle" />
          ))}
          <path d={`${line} V 100 H 0 Z`} className="fill-primary/20" />
          <path d={line} fill="none" strokeWidth={2} vectorEffect="non-scaling-stroke" className="stroke-primary" />
          <line x1={0} x2={1000} y1={100} y2={100} strokeWidth={1} vectorEffect="non-scaling-stroke" className="stroke-border" />
          {total > 0 && (
            <line
              x1={0}
              x2={1000}
              y1={100 - (total / max) * 100}
              y2={100 - (total / max) * 100}
              strokeWidth={1.5}
              strokeDasharray="6 4"
              vectorEffect="non-scaling-stroke"
              data-slot="current-count"
              className="stroke-muted-foreground"
            />
          )}
          {steps.map((s) => (
            <rect key={s.from} x={x(s.from)} y={0} width={x(s.to) - x(s.from)} height={100} fill="transparent" data-step={s.count}>
              <title>{`${clock(s.from)}–${clock(s.to)} · ${s.count} ${jobsWord(s.count)}`}</title>
            </rect>
          ))}
        </svg>
        <span />
        <div className="relative h-4" aria-hidden="true" data-slot="axis">
          {ticks.map((t) => (
            <span
              key={t.at}
              className={cn('absolute top-0 whitespace-nowrap', t.x < 0.06 ? '' : t.x > 0.94 ? '-translate-x-full' : '-translate-x-1/2')}
              style={{ left: `${t.x * 100}%` }}
            >
              {clock(t.at)}
            </span>
          ))}
        </div>
      </div>
    </div>
  )
}
