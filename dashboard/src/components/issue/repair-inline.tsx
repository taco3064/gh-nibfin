import { useState } from 'react'

import { InlineOperation } from '@/components/operation'
import { useCardText } from '@/lib/card-text'
import type { Command } from '@/lib/operation'
import type { Repair, StatusIssue } from '@/lib/status'

import { optionInputs, RepairSummary } from './repair-dialog'
import { repairLabels, replying } from './repair-reply'
import { issuesKey, optionKey, replyKey } from './use-repair-target'

export interface RepairAnswerProps {
  issue: StatusIssue
  repair: Repair
  // command answers the record; recommended is the option preselected.
  command: Command
  recommended: number
  // onFinished is called once the result is closed, or this is removed, after
  // an answer was sent.
  onFinished: () => void
  onApplying: (applying: boolean) => void
}

// RepairAnswer is the Repair dialog's answer of a waiting choice as part of
// the page (Proposal R9.54, R14.20): the same options and reply, where an
// option is sent at once and a reply stops at the preview of the exact
// comment. Cancel and Close start it over.
export function RepairAnswer({ issue, repair, command, recommended, onFinished, onApplying }: RepairAnswerProps) {
  const text = useCardText()
  const [last, setLast] = useState(String(recommended))
  const [round, setRound] = useState(0)
  return (
    <InlineOperation
      key={round}
      command={command}
      onClose={() => {
        setLast(String(recommended))
        setRound((n) => n + 1)
      }}
      onFinished={onFinished}
      onApplying={onApplying}
      title={text.t('repair.title', { number: issue.number })}
      initial={{ [issuesKey]: issue.url, [optionKey]: String(recommended), [replyKey]: '' }}
      intro={<RepairSummary issue={issue} repair={repair} />}
      inputs={optionInputs(issue, repair, last, setLast, text)}
      confirm={replying}
      labels={(values) => repairLabels(values, text)}
    />
  )
}
