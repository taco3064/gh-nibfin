// The BreadcrumbList JSON-LD of every docs page but Home (Proposal R9.87),
// read from the sidebar so that astro.config.mjs stays its only source.
import { defineRouteMiddleware, type StarlightRouteData } from '@astrojs/starlight/route-data'

import { jsonLdTag } from '@/app/lib/json-ld'
import { siteTitle } from '@/app/llms/site'
import { pageUrl } from '@/app/llms/url'

type Sidebar = StarlightRouteData['sidebar']

// The pages from a sidebar group down to the current page, or none when the
// current page is not in the sidebar. A group's parent page is its first entry,
// named like the group; a group without one adds nothing, because every crumb
// needs a URL.
export function breadcrumbTrail(sidebar: Sidebar): { name: string; href: string }[] {
  for (const entry of sidebar) {
    if (entry.type === 'link') {
      if (entry.isCurrent) return [{ name: entry.label, href: entry.href }]
      continue
    }
    const trail = breadcrumbTrail(entry.entries)
    if (!trail.length) continue
    const [first] = entry.entries
    const parent = first?.type === 'link' && first.label === entry.label && !first.isCurrent
    return parent ? [{ name: first.label, href: first.href }, ...trail] : trail
  }
  return []
}

export const onRequest = defineRouteMiddleware((context) => {
  const route = context.locals.starlightRoute
  // Starlight's route id of the index page is empty.
  if (route.id === '') return
  const trail = breadcrumbTrail(route.sidebar)
  if (!trail.length) return
  const home = { name: siteTitle, href: pageUrl('index', import.meta.env.BASE_URL, import.meta.env.SITE) }
  route.head.push(jsonLdTag({
    '@context': 'https://schema.org',
    '@type': 'BreadcrumbList',
    itemListElement: [home, ...trail].map(({ name, href }, i) => ({
      '@type': 'ListItem',
      position: i + 1,
      name,
      item: new URL(href, import.meta.env.SITE).href,
    })),
  }))
})
