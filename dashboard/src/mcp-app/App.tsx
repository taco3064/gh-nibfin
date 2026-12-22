// The shell of the MCP App: one compact card, the status card, the card of
// one of its Issues or the delivered-trend card (Proposal R14.16, R14.19,
// R14.20, R14.29). It has no session, no
// theme control and no live stream: Refresh reads again, and the header says
// so (Proposal R9.8). Nothing gives it a height tied to the viewport: the
// host's frame follows the card, and shrinks with it.

import { useCallback, useState, type MouseEvent } from 'react'
import { LoaderCircle, RefreshCw } from 'lucide-react'

import wordmark from '@/assets/nibfin-logo.png?inline'
import { FreshnessIndicator } from '@/components/shell/freshness-indicator'
import { RefreshOnlyBadge } from '@/components/shell/live-status'
import { Note } from '@/components/shell/note'
import { SectionLoading } from '@/components/shell/section-loading'
import { Button } from '@/components/ui/button'
import { useCardText } from '@/lib/card-text'

import { DeliveredCard, DeliveredPeriod } from './delivered-card'
import { IssueCard } from './issue-card'
import { externalLink } from './links'
import { StatusCard } from './status-card'
import { useCard, type ReadCard } from './use-card'

export function McpApp({ read, openLink }: { read: ReadCard; openLink?: (url: string) => void }) {
  const { t } = useCardText()
  const card = useCard(read)
  const { data, error, reading, drop } = card
  // open is the URL of the Issue whose card is shown; last is the one shown
  // before going back, whose row gets the focus again.
  const [open, setOpen] = useState<string>()
  const [last, setLast] = useState<string>()
  const [applying, setApplying] = useState(false)
  const [copy, setCopy] = useState<string>()

  const onApplying = useCallback(
    (on: boolean) => {
      if (on) drop()
      setApplying(on)
    },
    [drop],
  )

  const onClick = (e: MouseEvent) => {
    const url = externalLink(e.target)
    if (!url) return
    e.preventDefault()
    if (openLink) openLink(url)
    else setCopy(url)
  }

  const back = () => {
    setLast(open)
    setOpen(undefined)
  }
  const item = open === undefined ? undefined : data?.issues.find((i) => i.issue.url === open)

  return (
    // The click handler only catches bubbling clicks of anchors inside.
    <div onClick={onClick} className="mx-auto flex w-full max-w-xl flex-col gap-3 p-3">
      <header className="flex flex-col gap-2 border-b border-border-subtle pb-3">
        <div className="flex items-center justify-between gap-3">
          <h1 className="flex shrink-0 items-center">
            <img src={wordmark} alt="Nibfin" width={287} height={96} className="nf-brand-image h-6 w-auto" />
            <span className="sr-only"> {t('app.inClaude')}</span>
          </h1>
          <Button variant="outline" size="sm" onClick={card.refresh} disabled={reading || applying} data-action="refresh">
            {reading ? <LoaderCircle aria-hidden="true" className="motion-safe:animate-spin" /> : <RefreshCw aria-hidden="true" />}
            {reading ? t('app.refreshing') : t('app.refresh')}
          </Button>
        </div>
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <RefreshOnlyBadge />
          {data?.delivered && <DeliveredPeriod data={data.delivered} />}
          <FreshnessIndicator readAt={card.readAt} />
        </div>
      </header>
      <main className="flex flex-col gap-3">
        {copy && (
          <Note tone="info" data-note="link">
            {t('app.copyLink')} <span className="font-mono break-all">{copy}</span>
          </Note>
        )}
        {error && (
          <Note tone="danger" data-note="read-error">
            {t(data ? 'app.refreshFailed' : 'app.unreadable', { error: `${error.code}: ${error.message}` })}
          </Note>
        )}
        {open === undefined &&
          data?.notes.map((n) => (
            <Note key={n} tone="warning" data-note="not-read">
              {n}
            </Note>
          ))}
        {!data ? (
          reading && <SectionLoading label={t('app.reading')} />
        ) : data.delivered ? (
          <DeliveredCard data={data.delivered} />
        ) : open === undefined ? (
          <StatusCard data={data} onOpen={setOpen} focus={last} />
        ) : item ? (
          <IssueCard
            key={open}
            item={item}
            onBack={back}
            backDisabled={applying}
            answer={{
              answered: card.answered.has(open),
              readFailed: !reading && error !== undefined,
              onFinished: () => card.onAnswered(open),
              onApplying,
            }}
          />
        ) : (
          <section data-card="issue" className="flex flex-col gap-3">
            <p data-slot="not-listed" className="text-sm">
              {t('app.notListed')}
            </p>
            <Button variant="outline" size="sm" className="w-fit" onClick={back} data-action="back">
              {t('app.back')}
            </Button>
          </section>
        )}
      </main>
    </div>
  )
}
