import type { ReactNode } from 'react'
import { MemoryStick, Server, type LucideIcon } from 'lucide-react'

import { tones } from '@/components/issue/tones'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { memoryView, type Label } from '@/lib/runner'
import type { ApiError, HostReport } from '@/lib/status'
import { cn } from '@/lib/utils'

import { MemoryGauge } from './memory-gauge'

// The Station view's basic parts: an error line, a state badge and the host
// card with the machine and its memory budget.

export function ErrorText({ error, className }: { error: ApiError; className?: string }) {
  return (
    <p data-slot="error" className={cn('text-sm break-words text-danger', className)}>
      <code className="font-semibold">{error.code}</code>: {error.message}
    </p>
  )
}

export function Tag({ label, icon: I, slot, className }: { label: Label; icon?: LucideIcon; slot: string; className?: string }) {
  return (
    <Badge variant="outline" data-badge={slot} className={cn('whitespace-normal', tones[label.tone], className)}>
      {I && <I aria-hidden="true" />}
      {label.text}
    </Badge>
  )
}

// HostCard is the host: its machine state and the memory budget of its
// station's jobs, and children below them.
export function HostCard({ host, children }: { host: HostReport; children?: ReactNode }) {
  const h = host.host
  const memory = memoryView(host.memory)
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
              {memory && 'title' in memory ? memory.title : 'Memory budget'}
            </dt>
            <dd className="flex flex-col gap-1.5">
              {memory && 'error' in memory ? (
                <ErrorText error={memory.error} />
              ) : memory ? (
                <MemoryGauge memory={memory} />
              ) : (
                <p className="text-sm text-muted-foreground">Not read</p>
              )}
            </dd>
          </div>
        </dl>
        {children}
      </CardContent>
    </Card>
  )
}
