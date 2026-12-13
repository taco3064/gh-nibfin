// The site's llms.txt: each docs page's title, description and URL. The
// format is described in ../llms/format.ts.

import type { APIRoute } from 'astro'

import { llmsIndex } from '@/app/llms/format'
import { docsPages } from '@/app/llms/pages'
import { siteDescription, siteTitle } from '@/app/llms/site'

export const GET: APIRoute = async () =>
  new Response(llmsIndex({ title: siteTitle, description: siteDescription }, await docsPages()), {
    headers: { 'Content-Type': 'text/plain; charset=utf-8' },
  })
