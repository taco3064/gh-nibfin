// What the live numbers and panels of the site mean. Their values exist only
// while a page is open, so the text version describes them and gives none.

import type { RootContent } from 'mdast'

import { showcaseStart, sinceLabel } from '@/app/lib/summary'
import { list, paragraph } from '@/app/llms/md'

export const liveStatusBlocks = (): RootContent[] => [
  paragraph('These numbers are live: the page reads them from Nibfin’s public live data while it is open. The status line shows:'),
  list([
    'The connection: Connecting, Live, Reconnecting, or Disconnected: reconnecting. While not connected, the data shown is kept and may be out of date.',
    'Freshness: the time of the last good GitHub check, marked Current, or Stale when over 5 minutes old. Data no GitHub check has confirmed yet is marked so.',
    'A failed GitHub check, with its code and message.',
  ]),
]

const countItems = () => [
  `Issues since ${sinceLabel(showcaseStart)}: the Issues created since then in Nibfin’s own repositories.`,
  'Delivered automatically: the Issues closed with the delivered label since then.',
]

/** The two counts alone, as the Home page shows them. */
export const summaryCountBlocks = (): RootContent[] => [list(countItems())]

export const summaryBlocks = (): RootContent[] => [
  list([...countItems(), 'Delivered per day, last 7 days: one bar per Taipei day, today last, with the 7-day total.']),
]
