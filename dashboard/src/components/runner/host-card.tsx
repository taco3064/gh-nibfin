import type { ReactNode } from 'react'
import { MemoryStick, Server, type LucideIcon } from 'lucide-react'

import { tones } from '@/components/issue/tones'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { elapsed, jobLabel, type Label } from '@/lib/runner'
import type { Activity, ApiError, HostReport } from '@/lib/status'
import { cn } from '@/lib/utils'

import { MemoryGauge } from './memory-gauge'

// The parts both Runner views share: an error line, a state badge and the
// host card with the machine and its memory.

export function ErrorText({ error, className }: { error: ApiError; className?: string }) {
  return (
    <p data-slot="error" className={cn('text-sm break-words text-danger', className)}>
      <code className="font-semibold">{error.code}</code>: {error.message}
    </p>
  )
}

export function Tag({ label, icon: I, slot }: { label: Label; icon?: LucideIcon; slot: string }) {
  return (
    <Badge variant="outline" data-badge={slot} className={cn('whitespace-normal', tones[label.tone])}>
      {I && <I aria-hidden="true" />}
      {label.text}
    </Badge>
  )
}

// HostJobs lists the running Job containers no Runner was matched to, and
// says when the containers could not be read.
function HostJobs({ activity, now }: { activity?: Activity; now: number }) {
  if (!activity) return null
  const { unattributed, containersError, jobsError } = activity
  return (
    <>
      {unattributed.map((j, i) => {
        const took = elapsed(j.startedAt, now)
        return (
          <p key={i} data-slot="host-job" className="text-sm break-words">
            <span className="text-muted-foreground">Job running on this host: </span>
            {j.issueUrl ? (
              <a href={j.issueUrl} target="_blank" rel="noreferrer" className="font-medium text-link underline-offset-2 hover:underline">
                {jobLabel(j)}
              </a>
            ) : (
              <span className="font-medium">{jobLabel(j)}</span>
            )}
            {took && <span className="text-muted-foreground"> for {took}</span>}
          </p>
        )
      })}
      {containersError && containersError.message !== jobsError?.message && (
        <p data-slot="containers-error" className="text-sm break-words text-muted-foreground">
          Job containers could not be read: {containersError.code}: {containersError.message}
        </p>
      )}
    </>
  )
}

// HostCard is the host: its machine state and free memory, the repository
// the Actions runners serve and the Job containers no Runner was matched
// to (earlier path), and children below them.
export function HostCard({ host, activity, now, children }: { host: HostReport; activity?: Activity; now: number; children?: ReactNode }) {
  const h = host.host
  const m = host.memory
  const repo = host.runners.repo
  return (
    <Card className="gap-4 border-border-subtle py-4" data-card="host">
      <CardHeader className="px-4 sm:px-6">
        <CardTitle>
          <h2 className="flex items-center gap-2 text-base">
            <Server aria-hidden="true" className="size-5 shrink-0" />
            <span className="min-w-0 wrap-anywhere">{h.describe || 'This host'}</span>
          </h2>
        </CardTitle>
        {(h.machine || h.vmType) && (
          <CardDescription className="wrap-anywhere">
            {h.machine && (
              <>
                Machine <span className="font-medium text-foreground">{h.machine}</span>
              </>
            )}
            {h.machine && h.vmType && ' · '}
            {h.vmType && <>VM type {h.vmType}</>}
          </CardDescription>
        )}
      </CardHeader>
      <CardContent className="flex flex-col gap-4 px-4 sm:px-6">
        <dl className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-1.5">
            <dt className="text-sm text-muted-foreground">State</dt>
            <dd className="flex flex-col gap-1.5">
              {h.error ? (
                <ErrorText error={h.error} />
              ) : (
                <Tag slot="machine" label={h.running ? { text: 'Running', tone: 'success' } : { text: 'Stopped', tone: 'warning' }} />
              )}
            </dd>
          </div>
          <div className="flex flex-col gap-1.5">
            <dt className="flex items-center gap-1.5 text-sm text-muted-foreground">
              <MemoryStick aria-hidden="true" className="size-4" />
              Free memory
            </dt>
            <dd className="flex flex-col gap-1.5">
              {m?.error ? (
                <ErrorText error={m.error} />
              ) : m && m.totalKB > 0 ? (
                <MemoryGauge memory={m} />
              ) : (
                <p className="text-sm text-muted-foreground">Not read</p>
              )}
            </dd>
          </div>
        </dl>
        {repo && (
          <p data-slot="repo" className="text-sm break-words">
            <span className="text-muted-foreground">Runners serve </span>
            <span className="font-medium">{repo}</span>
          </p>
        )}
        <HostJobs activity={activity} now={now} />
        {children}
      </CardContent>
    </Card>
  )
}
