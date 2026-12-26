// The JSON-LD that describes the Nibfin app to search engines, on the Home page
// only (Proposal R9.87). It states only what is true: the price of 0 is the
// GitHub App's free plan, and there is no rating or review.
import { defineRouteMiddleware } from '@astrojs/starlight/route-data'

import { jsonLdTag } from '@/app/lib/json-ld'
import { connectorDirectoryUrl, marketplaceUrl } from '@/app/lib/store-links'
import { homeTitle, siteDescription } from '@/app/llms/site'
import { pageUrl } from '@/app/llms/url'
import { repos } from '@/worker/state'

// The platforms gh nibfin releases executables for. A test compares them with
// scripts/release-targets.sh, so the build needs no request for the Release.
export const operatingSystem = 'Linux, macOS, Windows'

export const onRequest = defineRouteMiddleware((context) => {
  const route = context.locals.starlightRoute
  // Starlight's route id of the index page is empty.
  if (route.id !== '') return
  route.head.push(jsonLdTag({
    '@context': 'https://schema.org',
    '@type': 'SoftwareApplication',
    name: homeTitle,
    description: siteDescription,
    url: pageUrl('index', import.meta.env.BASE_URL, import.meta.env.SITE),
    applicationCategory: 'DeveloperApplication',
    operatingSystem,
    offers: { '@type': 'Offer', price: 0 },
    sameAs: [marketplaceUrl, connectorDirectoryUrl, ...repos.map((repo) => `https://github.com/${repo}`)],
  }))
})
