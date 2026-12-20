// The titles search engines and link previews read, where they differ from the
// page's own title (Proposal R9.80, R9.87): the Home page, and each page whose
// frontmatter sets searchTitle. The page heading and the sidebar do not change.
import { defineRouteMiddleware, type StarlightRouteData } from '@astrojs/starlight/route-data'

import { homeTitle, siteTitle } from '@/app/llms/site'

type Head = StarlightRouteData['head']

function setTitle(head: Head, content: string) {
  const title = head.find((t) => t.tag === 'title')
  if (title) title.content = content
  else head.push({ tag: 'title', attrs: {}, content })
}

function setMeta(head: Head, key: 'name' | 'property', value: string, content: string) {
  const meta = head.find((t) => t.tag === 'meta' && t.attrs?.[key] === value)
  if (meta?.attrs) meta.attrs.content = content
  else head.push({ tag: 'meta', attrs: { [key]: value, content }, content: '' })
}

export const onRequest = defineRouteMiddleware((context) => {
  const route = context.locals.starlightRoute
  // Starlight's route id of the index page is empty.
  const home = route.id === ''
  const shared = home ? homeTitle : route.entry.data.searchTitle
  if (!shared) return
  // Home's title already holds the site name, so it takes no suffix.
  setTitle(route.head, home ? shared : `${shared} | ${siteTitle}`)
  setMeta(route.head, 'property', 'og:title', shared)
  setMeta(route.head, 'name', 'twitter:title', shared)
  if (home) setMeta(route.head, 'property', 'og:type', 'website')
})
