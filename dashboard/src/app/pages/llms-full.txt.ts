// The site's llms-full.txt: the full text of every docs page, in the format
// described in ../llms/format.ts. The build fails rather than publish a file
// that breaks it.

import type { APIRoute } from 'astro'
import { render } from 'astro:content'

import { storeHeroActions } from '@/app/lib/store-links'
import { checkLlmsFull, pageBlock } from '@/app/llms/format'
import { heroMarkdown } from '@/app/llms/hero'
import { htmlToMarkdown } from '@/app/llms/markdown'
import { docsPages } from '@/app/llms/pages'
import { createPageRenderer } from '@/app/llms/render'

export const GET: APIRoute = async ({ locals }) => {
  const pages = await docsPages()
  const renderPage = await createPageRenderer()
  const blocks: string[] = []
  for (const page of pages) {
    const { Content } = await render(page.entry)
    const body = htmlToMarkdown(await renderPage(Content, page.url, locals), page.url)
    // The web page's Home hero also shows the links to the public listings,
    // which its frontmatter does not hold.
    const own = page.entry.data.hero
    const hero = own && page.entry.id === 'index' ? { ...own, actions: [...(own.actions ?? []), ...storeHeroActions] } : own
    blocks.push(pageBlock(page, hero ? `${heroMarkdown(hero, page.title, page.url)}\n\n${body}` : body))
  }
  const text = blocks.join('\n')
  const problems = checkLlmsFull(text, pages)
  if (problems.length) throw new Error(`llms-full.txt is not publishable:\n${problems.join('\n')}`)
  return new Response(text, { headers: { 'Content-Type': 'text/plain; charset=utf-8' } })
}
