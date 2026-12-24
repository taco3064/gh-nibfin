// The site's robots.txt: every crawler may read the whole site, and the file
// names this build's sitemap index, under the origin and base path the build
// was given.

import type { APIRoute } from 'astro'

import { pageUrl } from '@/app/llms/url'

export const GET: APIRoute = () => {
  const sitemap = `${pageUrl('index', import.meta.env.BASE_URL, import.meta.env.SITE)}sitemap-index.xml`
  return new Response(`User-agent: *\nAllow: /\n\nSitemap: ${sitemap}\n`, {
    headers: { 'Content-Type': 'text/plain; charset=utf-8' },
  })
}
