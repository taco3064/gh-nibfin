import { heading, list, paragraph, serialize } from '@/app/llms/md'

import { liveStatusBlocks, summaryBlocks } from './live.text'

/** The Live page's panels, under the headings and anchors the page renders. */
export const livePageText = () =>
  serialize([
    ...liveStatusBlocks(),
    paragraph(
      'When the page connects and the stored data is over 5 minutes old, the status line says Updating and Capacity says it is waiting for the current data. This lasts until the first GitHub check answers, at most a minute.',
    ),
    heading(2, 'Summary', 'live-summary'),
    ...summaryBlocks(),
    heading(2, 'Capacity', 'live-capacity'),
    paragraph(
      'The own station of Nibfin’s operator: one card per concurrent job of the online stations. More concurrent jobs work more Issues in parallel. The number of jobs can change, because the station also works on other repositories.',
    ),
    list([
      'Counts: all jobs, busy jobs and idle jobs, then how many Jobs are queued and running.',
      'A busy card shows the repository, Issue number and title, stage and agent provider of its Job.',
      'An idle card is waiting for a job.',
      'With no card, the section says either that no station is online, or that a station is online but has no free place for these repositories right now, for example because it is busy with other work.',
      'Offline stations are counted apart; their jobs are not counted. No station or host name is shown.',
    ]),
    heading(2, 'Repositories', 'live-repos'),
    paragraph('A read-only view of one of Nibfin’s own repositories at a time, chosen from a list:'),
    list([
      'The repository, with a link to it on GitHub.',
      'A dependency graph of its open Issues and what blocks them. Stages come from labels only. Issues can be searched by title or number and filtered by stage, paused, pending or open blockers.',
      'Each Issue’s runs and their history, with links to GitHub.',
    ]),
  ])
