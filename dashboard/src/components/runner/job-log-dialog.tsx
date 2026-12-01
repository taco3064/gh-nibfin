import { useEffect, useState, type ReactNode } from 'react'
import { FileText, LoaderCircle } from 'lucide-react'

import { Note } from '@/components/shell/note'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { apiGetText, type Outcome } from '@/lib/session'

// jobLogPath is the Dashboard route of one job's local log.
function jobLogPath(id: string): string {
  return `/api/job-log?id=${encodeURIComponent(id)}`
}

// JobLog reads one job's local log when it mounts. The log holds agent
// output: it is shown only as text, never as HTML.
function JobLog({ id }: { id: string }) {
  const [log, setLog] = useState<Outcome<string>>()
  useEffect(() => {
    let live = true
    void apiGetText(jobLogPath(id)).then((r) => {
      if (live) setLog(r)
    })
    return () => {
      live = false
    }
  }, [id])
  if (!log) {
    return (
      <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground" data-state="reading">
        <LoaderCircle aria-hidden="true" className="size-4 motion-safe:animate-spin" />
        Reading the log…
      </p>
    )
  }
  if (!log.ok) {
    return (
      <Note tone={log.error.code === 'host_log_missing' ? 'warning' : 'danger'} data-note="log-error">
        The log could not be read: {log.error.code}: {log.error.message}
      </Note>
    )
  }
  return (
    <pre
      data-slot="job-log"
      tabIndex={0}
      aria-label="Job log"
      className="min-h-0 overflow-auto rounded-md border border-border-subtle bg-[var(--nf-code-bg)] p-3 font-mono text-xs leading-relaxed break-words whitespace-pre-wrap text-foreground focus-visible:outline-3 focus-visible:outline-offset-2 focus-visible:outline-ring"
    >
      {log.value === '' ? 'The log is empty.' : log.value}
    </pre>
  )
}

// JobLogDialog opens the local log of a job this host's nibfin-host runs or
// ran (Proposal R9.5). title names the job; trigger, when given, is the
// element that opens it (it must take a ref and its props, as DialogTrigger
// asChild passes them).
export function JobLogDialog({ id, title, trigger }: { id: string; title: string; trigger?: ReactNode }) {
  const [open, setOpen] = useState(false)
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        {trigger ?? (
          <Button variant="outline" size="sm" data-action="open-log">
            <FileText aria-hidden="true" />
            Open log
          </Button>
        )}
      </DialogTrigger>
      <DialogContent className="flex max-h-[calc(100svh-2rem)] flex-col bg-card sm:max-w-3xl">
        <DialogHeader className="pr-8 text-left">
          <DialogTitle>Job log</DialogTitle>
          <DialogDescription className="break-words">
            {title} · job <span className="font-mono break-all">{id}</span>
          </DialogDescription>
        </DialogHeader>
        {open && <JobLog id={id} />}
      </DialogContent>
    </Dialog>
  )
}
