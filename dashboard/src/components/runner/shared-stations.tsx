import { Server } from 'lucide-react'

import { sharedPlacesWords } from '@/lib/nibfin'
import type { SharedStation } from '@/lib/status'

// SharedStations lists a Worker's stations whose places another account
// shares: this account's jobs there and the job limit of the whole station,
// each when the Worker says. Without any such station it shows nothing.
export function SharedStations({ stations, id }: { stations: SharedStation[]; id: string }) {
  if (stations.length === 0) return null
  return (
    <div className="flex flex-col gap-2" data-slot="shared-stations">
      <h3 id={id} className="text-sm font-medium">
        Shared stations
      </h3>
      <ul aria-labelledby={id} className="flex flex-col divide-y divide-border-subtle rounded-lg border border-border-subtle bg-background">
        {stations.map((s, i) => (
          <li key={i} data-shared-station className="flex min-w-0 flex-col gap-1 p-3 text-sm [overflow-wrap:anywhere]">
            <p className="flex min-w-0 items-start gap-1.5 font-medium">
              <Server aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
              <span className="min-w-0">{s.name}</span>
            </p>
            {s.shared && (
              <p className="tabular-nums">
                {s.shared.busy} busy of {s.shared.total} for this account
              </p>
            )}
            <p className="text-muted-foreground">
              {sharedPlacesWords}
              {s.jobLimit !== undefined && ` Job limit of the whole station: ${s.jobLimit}.`}
            </p>
          </li>
        ))}
      </ul>
    </div>
  )
}
