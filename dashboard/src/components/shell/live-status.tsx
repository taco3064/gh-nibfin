import { Radio, RefreshCw, Unplug } from 'lucide-react'

import { tones } from '@/components/issue/tones'
import { Note } from '@/components/shell/note'
import { Badge } from '@/components/ui/badge'
import { useCardText } from '@/lib/card-text'
import { noStation } from '@/lib/shell'
import type { ApiError, PersonView } from '@/lib/status'
import type { HostFeed, Live } from '@/lib/use-status'

const text = (e: ApiError) => `${e.code}: ${e.message}`

// LiveBadge says whether the page updates by itself. Nothing shows while
// the stream connects.
export function LiveBadge({ live }: { live: Live }) {
  if (live.state === 'connecting') return null
  if (live.state === 'on') {
    return (
      <Badge variant="outline" data-slot="live" data-state="on" className={tones.success}>
        <Radio aria-hidden="true" />
        Live
      </Badge>
    )
  }
  return (
    <Badge variant="outline" data-slot="live" data-state="off" className={tones.warning}>
      <Unplug aria-hidden="true" />
      Live updates off
    </Badge>
  )
}

// RefreshOnlyBadge says that the page does not update by itself: it shows
// new data only when it is refreshed.
export function RefreshOnlyBadge() {
  const { t } = useCardText()
  return (
    <Badge variant="outline" data-slot="live" data-state="manual" className={tones.neutral}>
      <RefreshCw aria-hidden="true" />
      {t('badge.refreshOnly')}
    </Badge>
  )
}

// LiveNotes name why live updates stopped or are partial.
export function LiveNotes({
  live,
  hostFeed,
  checkError,
  liveReadError,
  data,
}: {
  live: Live
  hostFeed?: HostFeed
  checkError?: ApiError
  liveReadError?: ApiError
  data?: PersonView
}) {
  return (
    <>
      {live.state === 'off' && (
        <Note tone="warning" data-note="live-off">
          Live updates stopped: {text(live.error)}. Use Refresh to reconnect.
        </Note>
      )}
      {checkError && (
        <Note tone="warning" data-note="check-error">
          GitHub check failed: {text(checkError)}
        </Note>
      )}
      {liveReadError && (
        <Note tone="warning" data-note="live-read-error">
          Live re-read failed: {text(liveReadError)}. The data shown is kept.
        </Note>
      )}
      {live.state === 'on' && hostFeed && !hostFeed.watching && data && !noStation(data) && (
        <p data-note="host-feed" className="text-sm break-words text-muted-foreground">
          Local nibfin-host changes are not live
          {hostFeed.error ? `: ${text(hostFeed.error)}` : ''}; GitHub is still checked.
        </p>
      )}
    </>
  )
}
