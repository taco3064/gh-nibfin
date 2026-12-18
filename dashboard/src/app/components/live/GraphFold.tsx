import { useState, useSyncExternalStore, type ReactNode } from 'react'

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
export function GraphFold({ children }: { children: ReactNode }) {
  const phone = useSyncExternalStore(subscribe, isPhone, isPhone)
  const [open, setOpen] = useState(false)
  if (!phone) return children
  return (
    <details className="fold w-full min-w-0" data-slot="graph-fold" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>Open Issues and dependency graph</summary>
      {/* Rendered only while open: the graph measures its own width, which a
          closed block does not have. */}
      <div>{open && children}</div>
    </details>
  )
}
