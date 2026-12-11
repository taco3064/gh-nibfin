import { gib, usedFraction, type MemoryView } from '@/lib/runner'

// The half ring: a 180° arc from left to right around (60, 60).
const arc = 'M 10 60 A 50 50 0 0 1 110 60'

// MemoryGauge is the memory in use of the budget as a half-ring meter with the
// used and total GiB and what limits it. The ring is the meter's picture; its
// text says the same.
export function MemoryGauge({ memory }: { memory: MemoryView }) {
  const f = usedFraction(memory)
  if (f === null) return null
  const pct = Math.round(f * 100)
  const text = `${gib(memory.usedKB)} used of ${gib(memory.totalKB)}${memory.kind ? ` · ${memory.kind}` : ''}`
  return (
    <div className="flex flex-col gap-1.5">
      <div
        role="meter"
        aria-label={memory.title}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={pct}
        aria-valuetext={`${pct}% used, ${text}`}
        data-slot="memory-gauge"
        className="flex items-center gap-4"
      >
        <div className="relative w-28 shrink-0">
          <svg viewBox="0 0 120 66" aria-hidden="true" className="block w-full overflow-visible">
            <path d={arc} pathLength={100} fill="none" strokeWidth={10} strokeLinecap="round" className="stroke-muted" />
            {pct > 0 && (
              <path
                d={arc}
                pathLength={100}
                fill="none"
                strokeWidth={10}
                strokeLinecap="round"
                strokeDasharray={`${pct} 100`}
                className="stroke-primary"
              />
            )}
          </svg>
          <span aria-hidden="true" className="absolute inset-x-0 bottom-0 text-center font-heading text-lg leading-none font-semibold tabular-nums">
            {pct}%
          </span>
        </div>
        <p data-slot="memory" className="min-w-0 text-sm wrap-anywhere">
          <span className="font-semibold tabular-nums">{gib(memory.usedKB)}</span> <span className="text-muted-foreground">used of</span>{' '}
          <span className="tabular-nums">{gib(memory.totalKB)}</span>
          {memory.kind && <span className="text-muted-foreground"> · {memory.kind}</span>}
        </p>
      </div>
      {memory.hint && (
        <p data-slot="memory-hint" className="text-xs text-muted-foreground">
          {memory.hint}
        </p>
      )}
    </div>
  )
}
