import { labelStateDiagram } from '@/app/lib/label-flow'
import { labelStates, labelStatesCaption, outcomeText } from '@/app/lib/labels'
import { figureBlocks } from '@/app/llms/figure'
import { code, serialize, table } from '@/app/llms/md'

/** The label state flowchart, followed by one row per state with its outcome. */
export const labelStatesText = () =>
  serialize([
    ...figureBlocks(labelStateDiagram(labelStates), labelStatesCaption, { readingOrder: 'spec' }),
    table(
      ['State', 'When', 'Labels', 'Outcome', 'Meaning'],
      labelStates.map((s) => [code(s.id), s.when, s.labels.join(', '), outcomeText[s.outcome], s.meaning]),
    ),
  ])
