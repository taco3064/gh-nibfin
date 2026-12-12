import { ExternalLink } from 'lucide-react'

import { repairSpan, selfRepairCase } from '@/app/lib/self-repair-case'

const time = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hour12: false, timeZone: 'Asia/Taipei' })

/**
 * A real case from Nibfin's own repository: a change failed verification
 * after the merge, the failure was filed automatically, and the fix was
 * delivered. Each step links to the real Issue, pull request or run.
 */
export function SelfRepairCase() {
  return (
    <figure className="not-content m-0 flex flex-col gap-3" data-slot="self-repair-case-figure">
      <figcaption className="text-sm text-muted-foreground">
        A real case: from the failed verification to the green one took {repairSpan()}. Times are Asia/Taipei.
      </figcaption>
      <ol className="m-0 flex list-none flex-col gap-0 p-0" data-slot="self-repair-case">
        {selfRepairCase.map((step, i) => (
          <li key={step.at} className="relative flex gap-3 pb-4 last:pb-0" data-step={i + 1}>
            <span aria-hidden="true" className="flex flex-col items-center">
              <span className="mt-1.5 size-3 shrink-0 rounded-full border-2 border-primary bg-background" />
              {i < selfRepairCase.length - 1 && <span className="w-px flex-1 bg-border" />}
            </span>
            <div className="flex min-w-0 flex-col gap-1">
              <p className="m-0 flex flex-wrap items-baseline gap-x-2 text-sm">
                <time dateTime={step.at} className="tabular-nums text-muted-foreground">
                  {time.format(new Date(step.at))}
                </time>
                <span className="font-medium text-foreground">{step.title}</span>
              </p>
              {step.detail && <p className="m-0 text-sm text-muted-foreground">{step.detail}</p>}
              <p className="m-0 flex flex-wrap gap-x-3 gap-y-1 text-sm">
                {step.links.map((l) => (
                  <a key={l.href} href={l.href} className="inline-flex items-center gap-1 rounded-sm font-medium text-link underline-offset-4 hover:underline">
                    {l.label}
                    <ExternalLink aria-hidden="true" className="size-3" />
                  </a>
                ))}
              </p>
            </div>
          </li>
        ))}
      </ol>
    </figure>
  )
}
