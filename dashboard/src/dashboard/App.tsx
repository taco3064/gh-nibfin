import { useState } from 'react'
import wordmark from '@/assets/nibfin-logo.png?no-inline'
import { ConnectionCard } from '@/components/shell/connection-card'
import { LiveBadge, RefreshOnlyBadge } from '@/components/shell/live-status'
import { ViewsBody } from '@/components/shell/views-body'
import { ThemeControl } from '@/components/theme-control'
import { ViewBar } from '@/components/shell/view-bar'
import { Tabs } from '@/components/ui/tabs'
import { landingView, type View } from '@/lib/shell'
import { useRepoStatus } from '@/lib/use-repo-status'
import { useStatus } from '@/lib/use-status'

export function App() {
  const status = useStatus()
  // The repository read lives here so the chosen repository survives tab
  // switches; nothing is stored.
  const repoStatus = useRepoStatus()
  // picked is the view the person chose; landing is set once, from the
  // first successful read. Neither is stored, and a refresh changes neither.
  const [picked, setPicked] = useState<View>()
  const [landing, setLanding] = useState<View>()
  // The landing view needs the host, which a partial read may still lack.
  if (status.data && !status.loading.has('host') && landing === undefined) setLanding(landingView(status.data))
  const view = picked ?? landing ?? 'person'
  const connected = status.connection.state === 'connected'
  // On the repository view with a repository open, the header's freshness
  // and Refresh follow the repository read; otherwise the person read.
  const active = view === 'repo' && repoStatus.repo !== undefined ? repoStatus : status

  return (
    <Tabs value={view} onValueChange={(v) => setPicked(v as View)} className="flex min-h-svh flex-col gap-0">
      <header className="border-b border-border-subtle bg-card">
        <div className="mx-auto flex w-full max-w-5xl flex-wrap items-center justify-between gap-x-4 gap-y-3 px-4 py-3 sm:px-6">
          <h1 className="flex items-center">
            {/* Wide screens show the wordmark, narrow ones the "b" mark. Both are
                same-origin files: ?no-inline keeps the wordmark out of a data:
                URL, which the Dashboard CSP (img-src 'self') would block. The
                artwork is drawn for a dark background; nf-brand-image gives it
                dark letters in the light theme only (theme.css). */}
            <img src={wordmark} alt="Nibfin" width={287} height={96} className="nf-brand-image hidden h-8 w-auto sm:block" />
            <img
              src="/apple-touch-icon.png"
              alt="Nibfin"
              width={180}
              height={180}
              className="nf-brand-image h-8 w-auto sm:hidden"
            />
            <span className="sr-only"> dashboard</span>
          </h1>
          <ThemeControl />
          {connected && (
            <ViewBar
              badge={active === status ? <LiveBadge live={status.live} /> : <RefreshOnlyBadge />}
              readAt={active.readAt}
              reading={active.reading}
              onRefresh={active.refresh}
            />
          )}
        </div>
      </header>
      <main className="mx-auto flex w-full max-w-5xl flex-1 flex-col gap-4 px-4 py-6 sm:px-6 sm:py-8">
        {connected ? <ViewsBody status={status} repoStatus={repoStatus} onShowStation={() => setPicked('station')} /> : <ConnectionCard connection={status.connection} />}
      </main>
    </Tabs>
  )
}
