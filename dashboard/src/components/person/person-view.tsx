import { useState } from 'react'

import { IssueBulkActions, type SelectedIssue } from '@/components/issue'
import { Note } from '@/components/shell/note'
import { Button } from '@/components/ui/button'
import { SectionLoading } from '@/components/shell/section-loading'
import { accessOf, type Change } from '@/lib/issue'
import { useLoading } from '@/lib/loading-context'
import { filterIssues, keepSelection, type IssueFilter } from '@/lib/person'
import type { PersonView as PersonData } from '@/lib/status'

import { RepoGroup } from './repo-group'
import { SummaryTiles } from './summary-tiles'

// filterLine names the filter that is on, above the list.
const filterLine: Record<IssueFilter, (n: number) => string> = {
  waiting: (n) => `Showing ${n} ${n === 1 ? 'Issue that waits' : 'Issues that wait'} for you`,
  paused: (n) => `Showing ${n} paused ${n === 1 ? 'Issue' : 'Issues'}`,
}

const filterEmpty: Record<IssueFilter, string> = {
  waiting: 'No listed Issue waits for you.',
  paused: 'No listed Issue is paused.',
}

export interface PersonViewProps {
  data: PersonData
  onChanged: (changes: Change[]) => void
  // onShowStation opens the Station view from the Station tile.
  onShowStation?: () => void
}

// PersonView lists the open Issues with scope or request assigned to the
// current gh account, grouped by repository in the order of the data, under
// summary tiles. The Needs you tile limits the list to the Issues that wait for
// the person or to the paused ones; the tiles always count the whole read.
export function PersonView({ data, onChanged, onShowStation }: PersonViewProps) {
  const loading = useLoading()
  const listing = loading.has('repos')
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  const [filter, setFilter] = useState<IssueFilter | null>(null)
  const shown = filter ? filterIssues(data, filter) : data
  // A new read, or turning on or switching the filter, drops the selected
  // Issues the list no longer shows, so bulk actions never act on hidden
  // Issues.
  const [seen, setSeen] = useState({ data, filter })
  if (seen.data !== data || seen.filter !== filter) {
    setSeen({ data, filter })
    setSelected((prev) => keepSelection(prev, shown))
  }

  const repos = shown.repos ?? []
  const shownCount = repos.reduce((n, r) => n + (r.issues?.length ?? 0), 0)
  const chosen: SelectedIssue[] = repos.flatMap((r) =>
    (r.issues ?? [])
      .filter((i) => selected.has(i.url))
      .map((issue) => ({
        issue,
        repo: r.repo,
        access: accessOf(r, loading),
      })),
  )
  // The run legend shows once, above the first run strip: in the first group
  // that lists Issues, once the runs are read.
  const legendAt = loading.has('runs') || loading.has('jobs') ? -1 : repos.findIndex((r) => (r.issues?.length ?? 0) > 0)
  const onSelect = (url: string, on: boolean) =>
    setSelected((prev) => {
      const next = new Set(prev)
      if (on) next.add(url)
      else next.delete(url)
      return next
    })

  return (
    <section aria-labelledby="person-heading" className="flex flex-col gap-4" data-view="person">
      <div className="flex flex-col gap-1">
        <h2 id="person-heading" className="text-lg font-semibold tracking-tight">
          Your open Issues
        </h2>
        {loading.has('user') ? (
          <SectionLoading label="Reading your account…" data-loading="user" />
        ) : data.userError ? (
          <Note tone="danger">
            Account could not be read: {data.userError.code}: {data.userError.message}
          </Note>
        ) : (
          <p className="text-sm break-words text-muted-foreground">
            Open Issues with scope or request assigned to <span className="font-medium text-foreground">{data.user}</span> on{' '}
            <span className="font-medium text-foreground">{data.githubHost}</span>
          </p>
        )}
      </div>
      <SummaryTiles data={data} filter={filter} onFilter={setFilter} onShowStation={onShowStation} />
      {data.issuesError && (
        <Note tone="danger" data-note="issues-error">
          Issue search failed: {data.issuesError.code}: {data.issuesError.message}
        </Note>
      )}
      {data.truncated && (
        <Note tone="warning" data-note="truncated">
          GitHub's search returns at most 1,000 Issues; some may be missing.
        </Note>
      )}
      {listing && <SectionLoading label="Reading your Issues…" data-loading="repos" />}
      {filter && !listing && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border-subtle bg-muted px-3 py-2 text-sm" data-slot="filter">
          <p role="status" className="min-w-0 break-words">
            {filterLine[filter](shownCount)}
          </p>
          <Button variant="outline" size="sm" onClick={() => setFilter(null)} data-action="clear-filter">
            Clear
          </Button>
        </div>
      )}
      {!listing && repos.length === 0 && !data.issuesError && (
        <p className="rounded-md border border-dashed border-border-subtle px-4 py-8 text-center text-sm text-muted-foreground" data-empty={filter ?? 'issues'}>
          {filter ? filterEmpty[filter] : 'No open Issues with scope or request are assigned to you.'}
        </p>
      )}
      {chosen.length > 0 && (
        <IssueBulkActions selected={chosen} onChanged={onChanged} className="sticky top-2 z-10 shadow-sm" />
      )}
      {repos.map((r, i) => (
        <RepoGroup
          key={r.repo}
          legend={i === legendAt}
          group={r}
          githubHost={data.githubHost}
          selected={selected}
          onSelect={onSelect}
          onChanged={onChanged}
        />
      ))}
    </section>
  )
}
