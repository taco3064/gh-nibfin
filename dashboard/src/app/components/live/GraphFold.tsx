import { useState, useSyncExternalStore } from 'react'

import type { GraphFrameProps } from '@/components/repo/repo-view'
import { Note } from '@/components/shell/note'

const phoneQuery = '(max-width: 767px)'

function subscribe(changed: () => void) {
  const media = window.matchMedia(phoneQuery)
  media.addEventListener('change', changed)
  return () => media.removeEventListener('change', changed)
}

const isPhone = () => window.matchMedia(phoneQuery).matches

// GraphFold keeps the Live page short on a phone, where the graph is one long
// column of open Issues: it starts closed in the website's collapsible block.
// A wider screen shows the graph as it is. It is only used once the live data
// has arrived, so it never renders on the server.
//
// A closed block must not hide a failed read. When the Issues could not be
// read the graph is only its heading and the error, so it is not folded; when
// only some blockers or runs are missing, a warning stays beside the block.
export function GraphFold({ data, children }: GraphFrameProps) {
  const phone = useSyncExternalStore(subscribe, isPhone, isPhone)
  const [open, setOpen] = useState(false)
  if (!phone || data.issuesError) return children
  const partial = data.issues?.some((i) => i.blockedByError || i.runsError)
  return (
    <>
      <details className="fold w-full min-w-0" data-slot="graph-fold" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
        <summary>Open Issues and dependency graph</summary>
        {/* Rendered only while open: the graph measures its own width, which a
            closed block does not have. */}
        <div>{open && children}</div>
      </details>
      {partial && !open && (
        <Note tone="warning" data-note="graph-partial">
          Some blockers or runs could not be read. Open the graph to see which.
        </Note>
      )}
    </>
  )
}
