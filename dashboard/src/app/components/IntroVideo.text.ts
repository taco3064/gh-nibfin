import { introVideoCredit, introVideoCreditLabel, introVideoCreditUrl, introVideoLength, introVideoTitle, introVideoUrl } from '@/app/lib/intro-video'
import { link, paragraph, serialize } from '@/app/llms/md'

/**
 * The intro video: its title and length, linked to its YouTube page, then the
 * line on who built it.
 */
export const introVideoText = () => serialize([
  paragraph([link(introVideoTitle, introVideoUrl), ` (${introVideoLength})`]),
  paragraph([`${introVideoCredit} `, link(introVideoCreditLabel, introVideoCreditUrl)]),
])
