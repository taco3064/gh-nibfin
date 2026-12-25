import { caseTime, type CaseStep } from '@/app/lib/self-repair-case'
import { link, list, paragraph, serialize } from '@/app/llms/md'

/** A real self-repair case: its summary line, then each step with its links. */
export const selfRepairCaseText = ({ steps, summary }: { steps: CaseStep[]; summary: string }) =>
  serialize([
    paragraph(summary),
    list(
      steps.map((step) => [
        `${caseTime(step.at)}: ${step.title}.${step.detail ? ` ${step.detail}` : ''}`,
        ...step.links.flatMap((l) => [' ', link(l.label, l.href)]),
      ]),
      true,
    ),
  ])
