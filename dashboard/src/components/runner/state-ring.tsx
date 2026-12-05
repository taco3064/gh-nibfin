import type { RunnerCard } from '@/lib/nibfin'

// StateRing pictures a tile's state: a solid ring when idle, a primary ring
// with a slowly turning arc when busy (still under reduced motion), a dashed
// muted ring when offline. The tile's text names the state.
export function StateRing({ state }: { state: RunnerCard['state'] }) {
  return (
    <svg viewBox="0 0 40 40" aria-hidden="true" data-ring={state} className="size-10 shrink-0">
      {state === 'offline' ? (
        <circle cx="20" cy="20" r="16" fill="none" strokeWidth="3" strokeDasharray="4 4" className="stroke-border" />
      ) : state === 'idle' ? (
        <>
          <circle cx="20" cy="20" r="16" fill="none" strokeWidth="3" className="stroke-success" />
          <circle cx="20" cy="20" r="5" className="fill-success" />
        </>
      ) : (
        <>
          <circle cx="20" cy="20" r="16" fill="none" strokeWidth="3" className="stroke-primary/35" />
          <g className="origin-center motion-safe:animate-[spin_4s_linear_infinite]">
            <circle cx="20" cy="20" r="16" fill="none" strokeWidth="3" strokeLinecap="round" pathLength={100} strokeDasharray="30 70" className="stroke-primary" />
          </g>
          <circle cx="20" cy="20" r="5" className="fill-primary" />
        </>
      )}
    </svg>
  )
}
