import { LoaderCircle } from 'lucide-react'

import { PersonView } from '@/components/person/person-view'
import { RepoView } from '@/components/repo/repo-view'
import { LiveNotes } from '@/components/shell/live-status'
import { Note } from '@/components/shell/note'
import { StationView } from '@/components/runner/runner-view'
import { TabsContent } from '@/components/ui/tabs'
import { LoadingContext } from '@/lib/loading-context'
import type { Loading } from '@/lib/partial'
import { pickerSource } from '@/lib/repo'
import { views, type View } from '@/lib/shell'
import type { PersonView as PersonData } from '@/lib/status'
import type { RepoStatus } from '@/lib/use-repo-status'
import type { PersonStatus } from '@/lib/use-person-status'

// ViewsBody is the content of the three views, shared by the local Dashboard
// and the MCP App: the notes of the person read, then one tab panel per view.
// It must sit inside a Tabs element. Live notes show only for a source with a
// live stream.
export function ViewsBody({ status, repoStatus, onShowStation }: { status: PersonStatus; repoStatus: RepoStatus; onShowStation: () => void }) {
  const { data, readError } = status
  return (
    <>
      {status.live && (
        <LiveNotes
          live={status.live}
          hostFeed={status.hostFeed}
          checkError={status.checkError}
          liveReadError={status.liveReadError}
          data={data}
        />
      )}
      {readError && (
        <Note tone="danger" data-note="read-error">
          {data ? 'Refresh failed' : 'Status could not be read'}: {readError.code}: {readError.message}
        </Note>
      )}
      {views.map((v) => (
        <TabsContent key={v} value={v} className="flex flex-col gap-4" data-content={v}>
          {v === 'repo' ? (
            <RepoView
              status={repoStatus}
              source={pickerSource(repoStatus.data, data, repoStatus.loading, status.loading)}
              listReading={status.reading || repoStatus.reading}
            />
          ) : data ? (
            <LoadingContext value={status.loading}>
              <ViewContent
                view={v}
                data={data}
                loading={status.loading}
                onChanged={status.onChanged}
                refresh={status.refresh}
                onShowStation={onShowStation}
              />
            </LoadingContext>
          ) : (
            <NoData reading={status.reading} />
          )}
        </TabsContent>
      ))}
    </>
  )
}

function ViewContent({
  view,
  data,
  loading,
  onChanged,
  refresh,
  onShowStation,
}: {
  view: Exclude<View, 'repo'>
  data: PersonData
  loading: Loading
  onChanged: PersonStatus['onChanged']
  refresh: PersonStatus['refresh']
  onShowStation: () => void
}) {
  switch (view) {
    case 'person':
      return <PersonView data={data} onChanged={onChanged} onShowStation={onShowStation} />
    case 'station':
      // The Station view is the host's; it waits for the host read.
      if (loading.has('host')) return <NoData reading label="Reading the host…" />
      return <StationView data={data} onFinished={refresh} />
  }
}

function NoData({ reading, label = 'Reading status…' }: { reading: boolean; label?: string }) {
  if (!reading) return <p className="text-sm text-muted-foreground">No status data. Use Refresh to read it again.</p>
  return (
    <p role="status" data-state="reading" className="flex items-center gap-2 text-sm text-muted-foreground">
      <LoaderCircle aria-hidden="true" className="size-4 motion-safe:animate-spin" />
      {label}
    </p>
  )
}
