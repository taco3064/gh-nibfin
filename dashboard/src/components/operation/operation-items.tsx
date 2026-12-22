import { ArrowRight, Check, CircleAlert, CircleCheck, CircleHelp, Clock, LoaderCircle, UserRound, X } from 'lucide-react'

import { tones, type Tone } from '@/components/issue/tones'
import { Badge } from '@/components/ui/badge'
import { useCardText } from '@/lib/card-text'
import type { Phase, Row, Step } from '@/lib/operation'
import { cn } from '@/lib/utils'

type Icon = typeof Check

function Tag({ tone, icon: I, slot, children, spin }: { tone: Tone; icon: Icon; slot: string; children: string; spin?: boolean }) {
  return (
    <Badge variant="outline" data-badge={slot} className={cn('whitespace-normal', tones[tone])}>
      <I aria-hidden="true" className={cn(spin && 'motion-safe:animate-spin')} />
      {children}
    </Badge>
  )
}

function ProgressTag({ row }: { row: Row }) {
  const { t } = useCardText()
  switch (row.progress) {
    case 'waiting':
      return (
        <Tag tone="neutral" icon={Clock} slot="progress">
          {t('op.waiting')}
        </Tag>
      )
    case 'started':
      return (
        <Tag tone="info" icon={LoaderCircle} slot="progress" spin>
          {t('op.inProgress')}
        </Tag>
      )
    case 'done':
      return (
        <Tag tone="neutral" icon={Check} slot="progress">
          {t('op.done')}
        </Tag>
      )
    case 'failed':
      return (
        <Tag tone="danger" icon={X} slot="progress">
          {t('op.failed')}
        </Tag>
      )
  }
}

function ReadBackTag({ row }: { row: Row }) {
  const { t } = useCardText()
  if (!row.check) {
    return (
      <Tag tone="warning" icon={CircleHelp} slot="readback">
        {t('op.notReadBack')}
      </Tag>
    )
  }
  return row.check.confirmed ? (
    <Tag tone="success" icon={Check} slot="readback">
      {t('op.confirmed')}
    </Tag>
  ) : (
    <Tag tone="danger" icon={CircleAlert} slot="readback">
      {t('op.notConfirmed')}
    </Tag>
  )
}

function Transition({ row }: { row: Row }) {
  const { t } = useCardText()
  const s = row.step
  if (!s || s.noChange || (!s.current && !s.next)) return null
  return (
    <p data-slot="transition" className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-sm">
      <span className="sr-only">{t('op.state')} </span>
      <span className={cn('break-words', !s.current && 'text-muted-foreground italic')}>{s.current || t('op.unknown')}</span>
      <ArrowRight aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />
      <span className="sr-only">{t('op.becomes')} </span>
      <span className="font-medium break-words">{s.next || t('op.unknown')}</span>
    </p>
  )
}

function ItemRow({ row, phase }: { row: Row; phase: Phase }) {
  const { t } = useCardText()
  const s = row.step
  return (
    <li data-item={row.id} className="flex flex-col gap-1.5 py-3 first:pt-0 last:pb-0">
      <div className="flex flex-col gap-x-3 gap-y-1.5 sm:flex-row sm:items-start sm:justify-between">
        <p className="min-w-0 flex-1 break-words">
          <span className="font-medium">{row.action}</span> <span className="text-muted-foreground">{row.target}</span>
        </p>
        <div className="flex flex-wrap gap-1.5 sm:justify-end">
          {s?.noChange && (
            <Tag tone="neutral" icon={CircleCheck} slot="no-change">
              {t('op.noChange')}
            </Tag>
          )}
          {s?.blocked && !s.noChange && (
            <Tag tone="warning" icon={UserRound} slot="blocked">
              {t('op.needsYou')}
            </Tag>
          )}
          {s?.afterStart && (
            <Tag tone="info" icon={Clock} slot="after-start">
              {t('op.knownDuringApply')}
            </Tag>
          )}
          {(row.progress !== 'waiting' || (phase === 'applying' && !s?.noChange && !s?.afterStart && !s?.blocked)) && <ProgressTag row={row} />}
          {phase === 'finished' && !(s?.afterStart && !row.check) && <ReadBackTag row={row} />}
        </div>
      </div>
      {s?.detail && <p data-slot="item-detail" className="text-sm break-words whitespace-pre-wrap text-muted-foreground">{s.detail}</p>}
      {s?.afterStart && !row.check && (phase === 'applying' || phase === 'finished') && (
        <p data-slot="placeholder" className="text-sm break-words text-muted-foreground">
          {t('op.placeholder')}
        </p>
      )}
      {s?.blocked && !s.noChange && (
        <p data-slot="item-blocked" className="text-sm break-words text-warning">
          <code className="font-semibold">{s.blocked.code}</code>: {s.blocked.next}
        </p>
      )}
      {phase !== 'finished' && <Transition row={row} />}
      {row.error && (
        <p data-slot="item-error" className="text-sm break-words text-danger">
          <code className="font-semibold">{row.error.code}</code>: {row.error.message}
        </p>
      )}
      {phase === 'finished' && row.check && (
        <p data-slot="check" className="text-sm break-words">
          <span className="text-muted-foreground">{t('op.readBack')} </span>
          <span className="break-words">{row.check.state || t('op.noState')}</span>
          {!row.check.confirmed && row.check.reason && <span className="text-muted-foreground"> · {row.check.reason}</span>}
        </p>
      )}
    </li>
  )
}

// CheckingRow is the check a plan runs now, after the items it checked.
function CheckingRow({ check }: { check: string }) {
  const { t } = useCardText()
  return (
    <li data-slot="checking" className="flex flex-col gap-1.5 py-3 first:pt-0 last:pb-0">
      <div className="flex flex-col gap-x-3 gap-y-1.5 sm:flex-row sm:items-start sm:justify-between">
        <p className="min-w-0 flex-1 break-words">
          <span className="font-medium">{check}</span>
        </p>
        <div className="flex flex-wrap gap-1.5 sm:justify-end">
          <Tag tone="info" icon={LoaderCircle} slot="checking" spin>
            {t('op.checking')}
          </Tag>
        </div>
      </div>
    </li>
  )
}

// OperationItems lists the dialog's items with what the phase knows of them.
// While planning, checking names the check running now; it ends the list.
export function OperationItems({ rows, phase, label, checking }: { rows: readonly Row[]; phase: Phase; label: string; checking?: string }) {
  const { t } = useCardText()
  if (phase === 'planning') {
    if (rows.length === 0 && !checking) return null
  } else if (rows.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('op.noItems')}</p>
  }
  return (
    <>
      <ul aria-label={label} className="divide-y divide-border-subtle">
        {rows.map((r) => (
          <ItemRow key={r.id} row={r} phase={phase} />
        ))}
        {phase === 'planning' && checking && <CheckingRow check={checking} />}
      </ul>
      {phase === 'planning' && (
        <p aria-live="polite" className="sr-only">
          {checking ? t('op.checkingItem', { item: checking }) : ''}
        </p>
      )}
    </>
  )
}

export function Notes({ notes }: { notes: readonly string[] }) {
  const { t } = useCardText()
  if (notes.length === 0) return null
  return (
    <section aria-label={t('op.notes')} className="flex flex-col gap-1.5">
      <h3 className="text-sm font-semibold">{t('op.notes')}</h3>
      <ul className="flex list-disc flex-col gap-1 pl-5 text-sm break-words text-muted-foreground">
        {notes.map((n, i) => (
          <li key={i}>{n}</li>
        ))}
      </ul>
    </section>
  )
}

// BlockedMessage is the failure shown when changes remain that this session
// does not apply: each one names its code and the next step.
export function BlockedMessage({ steps }: { steps: readonly Step[] }) {
  if (steps.length === 0) return null
  return (
    <div role="alert" data-slot="blocked" className={cn('flex items-start gap-2 rounded-md px-3 py-2 text-sm', tones.danger)}>
      <CircleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
      <div className="min-w-0 break-words">
        <p className="font-medium">These changes are not applied from this session. Someone has to make them.</p>
        <ul className="mt-1 flex flex-col gap-1">
          {steps.map((s) => (
            <li key={s.id} data-blocked={s.id}>
              <span className="font-medium">{s.action}</span> {s.target}: <code className="font-semibold">{s.blocked?.code}</code>: {s.blocked?.next}
            </li>
          ))}
        </ul>
      </div>
    </div>
  )
}
