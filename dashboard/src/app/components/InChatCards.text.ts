import { list, paragraph, serialize } from '@/app/llms/md'

/** The three in-chat cards, each with what its picture shows. */
export const inChatCardsText = () =>
  serialize([
    paragraph('The in-chat view shows three cards, each in a dark and a light theme:'),
    list([
      'Status card: the numbers of what you asked about and up to five Issues, those that need you first and then paused ones, each group with its number; your own also lists up to five manual Issues.',
      'Issue card: the stage, open blockers and jobs of one Issue, and a waiting choice to answer.',
      'Delivered-trend card: the period total and one bar per day, stacked by repository, with incomplete days marked. Its header shows the period and time zone.',
    ]),
  ])
