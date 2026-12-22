import { commandByApi } from '@/lib/commands'
import { englishText, useCardText, type CardText } from '@/lib/card-text'
import { recommendedOption } from '@/lib/issue'
import { fieldsOf, type Command } from '@/lib/operation'
import type { Repair } from '@/lib/status'
import { useCommands, type CommandsState } from '@/lib/use-commands'

// The resume command's request fields the Repair dialog fills.
export const issuesKey = 'issues'
export const optionKey = 'option'
export const replyKey = 'reply'

// RepairTarget is what the Repair button opens: for a choose record the
// resume command that answers it with an option or in the person's own
// words, and the option to preselect, or why it cannot be answered here.
// readOnly is a record the viewer may read but not answer.
export type RepairTarget =
  | { ready: true; command?: Command; recommended?: number }
  | { ready: false; reason: string; readOnly?: boolean }

// useRepairTarget reads the command schema only for an
// answerable choose record; the advice of an act record needs no command.
export function useRepairTarget(repair: Repair | undefined, enabled: boolean): RepairTarget {
  const choose = enabled && repair?.state === 'choose' && repair.canAnswer !== false
  const load = useCommands(choose)
  return resolveRepairTarget(repair, enabled, load, useCardText())
}

// resolveRepairTarget is the target for a repair record, given whether the
// Repair button is enabled and the state of the command schema read.
export function resolveRepairTarget(repair: Repair | undefined, enabled: boolean, load: CommandsState, text: CardText = englishText): RepairTarget {
  if (!enabled || repair?.state !== 'choose') return { ready: true }
  if (repair.canAnswer === false) return { ready: false, reason: text.t('repair.reason.write'), readOnly: true }
  const recommended = recommendedOption(repair)
  if (recommended === undefined) return { ready: false, reason: text.t('repair.reason.noOptions') }
  if (load.state === 'loading') return { ready: false, reason: text.t('repair.reason.reading') }
  if (load.state === 'failed') return { ready: false, reason: `Commands could not be loaded: ${load.error.code}: ${load.error.message}` }
  const command = commandByApi(load.commands, 'resume')
  if (!command) return { ready: false, reason: 'The server offers no resume command.' }
  const keys = fieldsOf(command).map((f) => f.key)
  if (!keys.includes(optionKey) || !keys.includes(issuesKey)) return { ready: false, reason: 'The server’s resume command takes no option.' }
  if (!keys.includes(replyKey)) return { ready: false, reason: 'The server’s resume command takes no reply; upgrade gh-nibfin.' }
  return { ready: true, command, recommended }
}
