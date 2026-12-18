// The JSON-LD that describes Nibfin to search engines, on the Home page only.
// It states only what the site already says: no price or rating.
import { defineRouteMiddleware } from '@astrojs/starlight/route-data'

import { siteDescription, siteTitle } from '@/app/llms/site'
import { pageUrl } from '@/app/llms/url'

export const onRequest = defineRouteMiddleware((context) => {
  const route = context.locals.starlightRoute
  // Starlight's route id of the index page is empty.
  if (route.id !== '') return
  const data = {
    '@context': 'https://schema.org',
    '@type': 'SoftwareApplication',
    name: siteTitle,
    description: siteDescription,
    url: pageUrl('index', import.meta.env.BASE_URL, import.meta.env.SITE),
    sameAs: 'https://github.com/taco3064/gh-nibfin',
  }
  // The content is written into the script as is, so "<" is escaped to keep a
  // value from ending the element.
  const content = JSON.stringify(data).replaceAll('<', '\\u003c')
  route.head.push({ tag: 'script', attrs: { type: 'application/ld+json' }, content })
})
