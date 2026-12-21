import { liveStatusBlocks, summaryCountBlocks } from '@/app/components/live/live.text'
import { link, paragraph, serialize } from '@/app/llms/md'

/** The Home page's live summary. */
export const liveSummaryText = (_props: object, { pageUrl }: { pageUrl: string }) =>
  serialize([
    ...liveStatusBlocks(),
    ...summaryCountBlocks(),
    paragraph(link('See the live view', new URL(`${import.meta.env.BASE_URL.replace(/\/?$/, '/')}live/`, pageUrl).href)),
  ])
