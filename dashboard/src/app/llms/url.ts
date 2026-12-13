/** pageUrl is a docs entry's absolute URL on the site; the "index" entry is the site's root. */
export function pageUrl(id: string, base: string, site: string): string {
  const root = new URL(base.replace(/\/?$/, '/'), site)
  return id === 'index' ? root.href : new URL(`${id}/`, root).href
}
