import { storeListings } from '@/app/lib/store-links'
import { link, paragraph, serialize } from '@/app/llms/md'

/** The store badge row, with each listing under its full name. */
export const storeBadgesText = () =>
  serialize([paragraph(['Available on ', ...storeListings.flatMap(({ name, url }, i) => [...(i ? [' and '] : []), link(name, url)])])])
