/// <reference types="@astrojs/starlight" />
// Adds the links to Nibfin's public listings after the Home page hero's own
// buttons. They are added here because the hero's buttons are written in the
// page's frontmatter, which cannot read the shared URLs. Starlight gives each
// request its own copy of the page data, so no other page changes.
import { defineRouteMiddleware } from '@astrojs/starlight/route-data'

import { storeHeroActions } from '@/app/lib/store-links'

export const onRequest = defineRouteMiddleware((context) => {
  const route = context.locals.starlightRoute
  // Starlight's route id of the index page is empty.
  if (route.id !== '') return
  route.entry.data.hero?.actions.push(...storeHeroActions)
})
