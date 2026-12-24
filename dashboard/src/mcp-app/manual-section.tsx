// The status card's section of the user's manual Issues, apart from those
// that need an answer (Proposal R14.19, R14.38). A row opens the Issue's
// GitHub page: it is a plain link, which the shell hands to the host.

import { ExternalMark } from '@/components/issue/external-mark'
import { tones } from '@/components/issue/tones'
import { Badge } from '@/components/ui/badge'
import { useCardText } from '@/lib/card-text'
import { safeLink } from '@/lib/issue'
import { cn } from '@/lib/utils'

import { maxRows } from './cards'
import type { ManualIssue } from './manual'
import { rowClass, rowShape } from './row'

// State says whether the Issue can be done now, and if not why it waits.
function State({ issue }: { issue: ManualIssue }) {
  const { t } = useCardText()
  const held = !!issue.pause || !!issue.pending
  const badges = issue.ready
    ? [{ key: 'ready', words: t('manual.ready'), tone: tones.success }]
    : [
        // With no visible reason the blocker count is shown as given.
        ...(issue.openBlockers > 0 || !held
          ? [{ key: 'waiting', words: t('manual.waiting', { count: issue.openBlockers }), tone: tones.neutral }]
          : []),
        ...(issue.pause ? [{ key: 'paused', words: t('need.paused'), tone: tones.warning }] : []),
        ...(issue.pending ? [{ key: 'pending', words: t('need.pending'), tone: tones.warning }] : []),
      ]
  return badges.map(({ key, words, tone }) => (
    <Badge key={key} variant="outline" data-manual-state={key} className={cn(tone, 'max-w-full shrink whitespace-normal')}>
      {words}
    </Badge>
  ))
}

function Row({ issue }: { issue: ManualIssue }) {
  const { t } = useCardText()
  const href = safeLink(issue.url)
  const body = (
    <>
      <span className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="text-sm font-medium break-words">
          <span className="text-muted-foreground tabular-nums">{`#${issue.number}`}</span> {issue.title}
        </span>
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <State issue={issue} />
          <span className="text-xs break-all text-muted-foreground">{issue.repo}</span>
        </span>
        <span data-slot="manual-blocking" className="text-xs break-words text-muted-foreground">
          {t('manual.dependents', { count: issue.blocking })}
        </span>
      </span>
      {href && (
        <span className="shrink-0 text-muted-foreground">
          <ExternalMark label={t('link.github')} />
        </span>
      )}
    </>
  )
  return href ? (
    <a href={href} target="_blank" rel="noreferrer" data-manual-issue={href} className={cn(rowClass, 'text-foreground no-underline')}>
      {body}
    </a>
  ) : (
    <div className={rowShape}>{body}</div>
  )
}

export function ManualSection({ issues }: { issues: ManualIssue[] }) {
  const { t } = useCardText()
  const rows = issues.slice(0, maxRows)
  const more = issues.length - rows.length
  return (
    <section aria-label={t('manual.section')} data-slot="manual" className="flex flex-col gap-2">
      <h3 className="text-sm font-semibold">{t('manual.heading', { count: issues.length })}</h3>
      <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
        {rows.map((issue) => (
          <li key={`${issue.repo}#${issue.number}`}>
            <Row issue={issue} />
          </li>
        ))}
      </ul>
      {more > 0 && (
        <p data-slot="manual-more" className="text-sm text-muted-foreground">
          {t('status.moreIssues', { count: more })}
        </p>
      )}
    </section>
  )
}
