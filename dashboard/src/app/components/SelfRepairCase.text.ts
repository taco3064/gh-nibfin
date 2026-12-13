import { caseSummary, caseTime, selfRepairCase } from '@/app/lib/self-repair-case'
import { link, list, paragraph, serialize } from '@/app/llms/md'

/** The real self-repair case: its opening line, then each step with its links. */
export const selfRepairCaseText = () =>
  serialize([
    paragraph(caseSummary()),
    list(
      selfRepairCase.map((step) => [
        `${caseTime(step.at)}: ${step.title}.${step.detail ? ` ${step.detail}` : ''}`,
        ...step.links.flatMap((l) => [' ', link(l.label, l.href)]),
      ]),
      true,
    ),
  ])
