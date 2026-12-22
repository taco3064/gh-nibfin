import { useEffect, useState } from 'react'
import { Clock, History } from 'lucide-react'

import { tones } from '@/components/issue/tones'
import { Badge } from '@/components/ui/badge'
import { useCardText } from '@/lib/card-text'
import { freshness } from '@/lib/shell'
import { formatClock } from '@/lib/utils'

// FreshnessIndicator shows the time of the data and whether it is stale.
// One timer re-renders it when the data turns stale; it never reads.
export function FreshnessIndicator({ readAt }: { readAt?: number }) {
  const { t, node } = useCardText()
  // expired is the readAt whose stale time has passed.
  const [expired, setExpired] = useState<number>()
  useEffect(() => {
    if (readAt === undefined) return
    const { staleAt } = freshness(readAt, Date.now())
    const t = setTimeout(() => setExpired(readAt), Math.max(0, staleAt - Date.now()))
    return () => clearTimeout(t)
  }, [readAt])

  if (readAt === undefined) {
    return (
      <p data-slot="freshness" data-state="none" className="text-sm text-muted-foreground">
        {t('fresh.none')}
      </p>
    )
  }
  const stale = expired === readAt
  const at = new Date(readAt)
  return (
    <p data-slot="freshness" data-state={stale ? 'stale' : 'current'} className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
      <span className="text-muted-foreground">
        {node('fresh.from', { time: <time dateTime={at.toISOString()}>{formatClock(at)}</time> })}
      </span>
      {stale ? (
        <Badge variant="outline" className={tones.warning}>
          <History aria-hidden="true" />
          {t('fresh.stale')}
        </Badge>
      ) : (
        <Badge variant="outline" className={tones.success}>
          <Clock aria-hidden="true" />
          {t('fresh.current')}
        </Badge>
      )}
    </p>
  )
}
