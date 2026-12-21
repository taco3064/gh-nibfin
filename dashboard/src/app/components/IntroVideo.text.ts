import { introVideoLength, introVideoPage, introVideoTitle } from '@/app/lib/intro-video'
import { link, paragraph, serialize } from '@/app/llms/md'

/** The intro film: its title and length, linked to the page that plays it. */
export const introVideoText = () => serialize([paragraph([link(introVideoTitle, introVideoPage), ` (${introVideoLength})`])])
