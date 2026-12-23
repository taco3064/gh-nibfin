import { liveStatusBlocks } from '@/app/components/live/live.text'
import { showcaseStart, sinceLabel } from '@/app/lib/summary'
import { list, paragraph, serialize } from '@/app/llms/md'

/** The In practice results panel: what each number means. */
export const practiceResultsText = () =>
  serialize([
    ...liveStatusBlocks(),
    list([
      'Delivered: Issues closed with the delivered label.',
      'Found and fixed by itself: failure reports Nibfin filed itself, closed as fixed. Requests Nibfin Plus opens for website errors, CodeQL alerts, dependency vulnerabilities, dependency updates, language security updates and language version upgrades are not counted, nor the spec updates of its removed Specification sync.',
      'Break rate: the failures found and fixed by itself divided by delivered. Duplicate reports are not counted as failures.',
      'Stuck now: open Issues waiting on a person (pending).',
      'Duplicate reports: the same failure reported again, closed as not planned. Shown apart from the failures. The same Plus requests are left out.',
    ]),
    paragraph(`The numbers count from ${sinceLabel(showcaseStart)}, over Nibfin’s own repositories, and include the failures.`),
  ])
