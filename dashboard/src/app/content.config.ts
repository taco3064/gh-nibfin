import { defineCollection } from 'astro:content'
import { z } from 'astro/zod'
import { docsLoader } from '@astrojs/starlight/loaders'
import { docsSchema } from '@astrojs/starlight/schema'

export const collections = {
  docs: defineCollection({
    loader: docsLoader(),
    // searchTitle replaces the page title in search results and link previews,
    // for a page whose sidebar label alone does not name its topic.
    schema: docsSchema({ extend: z.object({ searchTitle: z.string().trim().min(1).optional() }) }),
  }),
}
