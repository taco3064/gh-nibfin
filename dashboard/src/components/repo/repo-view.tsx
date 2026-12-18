import { LoaderCircle } from 'lucide-react'
import type { ComponentType, ReactNode } from 'react'

import { Note } from '@/components/shell/note'
import { LoadingContext } from '@/lib/loading-context'
import type { PickerSource } from '@/lib/repo'
import { ReadOnlyContext, type RepoSource, type RepoViewData } from '@/lib/repo-source'

import { DependencyGraph } from './dependency-graph'
import { RepoPicker } from './repo-picker'
import { RepoSummary } from './repo-summary'

export interface RepoViewProps {
  status: RepoSource
  // source is the picker list with the host of the read that supplied it.
  source?: PickerSource
  listReading: boolean
  // readOnly removes every operation: pause, resume, init, upgrade,
  // selection and manual entry. Run-history dialogs and links stay.
  readOnly?: boolean
  // graphFrame, when set, wraps the dependency graph. It gets the graph's
  // data, so that a frame which hides the graph can still report failed reads.
  graphFrame?: ComponentType<GraphFrameProps>
}

export interface GraphFrameProps {
  data: RepoViewData
  children: ReactNode
}

const Unframed = ({ children }: GraphFrameProps) => children

// RepoView is the repository view: the picker, then the open repository's
// summary and its dependency graph. Until the first read is complete, each
// section shows as it arrives, with its own loading state until then.
export function RepoView({ status, source, listReading, readOnly = false, graphFrame: GraphFrame = Unframed }: RepoViewProps) {
  const { data, readError, reading, loading } = status
  const current = data?.repo ?? status.repo
  const partial = data !== undefined && loading.size > 0
  return (
    <ReadOnlyContext value={readOnly}>
      <section aria-label="Repository" className="flex flex-col gap-4" data-view="repo">
        <RepoPicker source={source} listReading={listReading} current={current} onOpen={status.open} />
        {readError && (
          <Note tone="danger" data-note="repo-read-error">
            {data ? 'Refresh failed' : `${status.repo} could not be read`}: {readError.code}: {readError.message}
          </Note>
        )}
        {(!data || partial) && reading && (
          <p role="status" data-state="repo-reading" className="flex items-center gap-2 text-sm text-muted-foreground">
            <LoaderCircle aria-hidden="true" className="size-4 motion-safe:animate-spin" />
            {partial ? `Reading the rest of ${data.repo}…` : `Reading ${status.repo}…`}
          </p>
        )}
        {data && (
          <LoadingContext value={loading}>
            <RepoSummary data={data} onFinished={status.refresh} />
            <GraphFrame data={data}>
              <DependencyGraph data={data} onChanged={status.onChanged} />
            </GraphFrame>
          </LoadingContext>
        )}
      </section>
    </ReadOnlyContext>
  )
}
