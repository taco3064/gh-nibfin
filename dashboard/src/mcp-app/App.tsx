// The shell of the MCP App: the Dashboard's tabs, header row and views over
// the data source of the Worker's MCP tools (Proposal R14.16). It has no
// session, no theme control and no live stream: Refresh reads again, and the
// header says so (Proposal R9.8).

import { useEffect, useState, type MouseEvent } from 'react'

import wordmark from '@/assets/nibfin-logo.png?inline'
import { RefreshOnlyBadge } from '@/components/shell/live-status'
import { Note } from '@/components/shell/note'
import { ViewBar } from '@/components/shell/view-bar'
import { ViewsBody } from '@/components/shell/views-body'
import { Tabs } from '@/components/ui/tabs'
import type { View } from '@/lib/shell'
import { usePersonStatus } from '@/lib/use-person-status'
import { useRepoStatus } from '@/lib/use-repo-status'

import { externalLink } from './links'
import type { Opening } from './mcp-source'

// openingView is the view the tool that opened the view shows: the first view
// follows the tool, since there is no local machine to choose by (Proposal
// R9.18 is written for a local station).
export function openingView(opening: Opening | undefined): View {
  switch (opening?.tool) {
    case 'view_repo':
      return 'repo'
    case 'view_hosts':
      return 'station'
    default:
      return 'person'
  }
}

export function McpApp({ opening, openLink }: { opening?: Opening; openLink?: (url: string) => void }) {
  const status = usePersonStatus(true)
  const repoStatus = useRepoStatus()
  const [picked, setPicked] = useState<View>()
  const [copy, setCopy] = useState<string>()
  const view = picked ?? openingView(opening)
  const open = repoStatus.open
  const repo = opening?.tool === 'view_repo' && typeof opening.args.repo === 'string' ? opening.args.repo : undefined

  // A view opened by view_repo shows that repository at once.
  useEffect(() => {
    if (repo) open(repo)
  }, [repo, open])

  const active = view === 'repo' && repoStatus.repo !== undefined ? repoStatus : status

  const onClick = (e: MouseEvent) => {
    const url = externalLink(e.target)
    if (!url) return
    e.preventDefault()
    if (openLink) openLink(url)
    else setCopy(url)
  }

  return (
    // The click handler only catches bubbling clicks of anchors inside.
    <div onClick={onClick}>
      <Tabs value={view} onValueChange={(v) => setPicked(v as View)} className="flex min-h-svh flex-col gap-0">
        <header className="border-b border-border-subtle bg-card">
          <div className="mx-auto flex w-full max-w-5xl flex-wrap items-center justify-between gap-x-4 gap-y-3 px-4 py-3 sm:px-6">
            <h1 className="flex items-center">
              <img src={wordmark} alt="Nibfin" width={287} height={96} className="nf-brand-image h-8 w-auto" />
              <span className="sr-only"> in Claude</span>
            </h1>
            <ViewBar badge={<RefreshOnlyBadge />} readAt={active.readAt} reading={active.reading} onRefresh={active.refresh} />
          </div>
        </header>
        <main className="mx-auto flex w-full max-w-5xl flex-1 flex-col gap-4 px-4 py-6 sm:px-6 sm:py-8">
          {copy && (
            <Note tone="info" data-note="link">
              Claude does not open links from here. Copy the address: <span className="font-mono break-all">{copy}</span>
            </Note>
          )}
          <ViewsBody status={status} repoStatus={repoStatus} onShowStation={() => setPicked('station')} />
        </main>
      </Tabs>
    </div>
  )
}
