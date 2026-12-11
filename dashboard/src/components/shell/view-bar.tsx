import type { ReactNode } from 'react'
import { FolderGit2, LoaderCircle, RefreshCw, Server, UserRound, type LucideIcon } from 'lucide-react'

import { FreshnessIndicator } from '@/components/shell/freshness-indicator'
import { Button } from '@/components/ui/button'
import { TabsList, TabsTrigger } from '@/components/ui/tabs'
import { viewLabels, views, type View } from '@/lib/shell'

const viewIcons: Record<View, LucideIcon> = { person: UserRound, repo: FolderGit2, station: Server }

// ViewBar is the header row both shells share, the local Dashboard's and the
// MCP App's: the view tabs, the badge that says how the view stays current,
// when it was read and Refresh. It must sit inside a Tabs element.
export function ViewBar({
  badge,
  readAt,
  reading,
  onRefresh,
}: {
  badge: ReactNode
  readAt?: number
  reading: boolean
  onRefresh: () => void
}) {
  return (
    <div className="flex w-full flex-wrap items-center justify-between gap-x-4 gap-y-3">
      <TabsList aria-label="Views" className="w-full sm:w-fit">
        {views.map((v) => {
          const Icon = viewIcons[v]
          return (
            <TabsTrigger key={v} value={v} className="px-3">
              <Icon aria-hidden="true" />
              {viewLabels[v]}
            </TabsTrigger>
          )
        })}
      </TabsList>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {badge}
        <FreshnessIndicator readAt={readAt} />
        <Button variant="outline" size="sm" onClick={onRefresh} disabled={reading} data-action="refresh">
          {reading ? <LoaderCircle aria-hidden="true" className="motion-safe:animate-spin" /> : <RefreshCw aria-hidden="true" />}
          {reading ? 'Refreshing…' : 'Refresh'}
        </Button>
      </div>
    </div>
  )
}
