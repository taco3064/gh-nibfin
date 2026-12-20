// The docs pages of the text version, in a stable order: the Home page first,
// then by entry id.

import { getCollection } from 'astro:content'

import { descriptionProblems } from '@/app/lib/search-descriptions'

import type { PageEntry } from './format'
import type { Hero } from './hero'
import { pageUrl } from './url'

// DocsEntry is what the text version reads of a docs collection entry.
export interface DocsEntry {
  id: string
  data: { title: string; description?: string; hero?: Hero }
}

export interface DocsPage extends PageEntry {
  entry: DocsEntry
}

export async function docsPages(): Promise<DocsPage[]> {
  const entries: DocsEntry[] = await getCollection('docs')
  const problems = descriptionProblems(entries.map(({ id, data }) => ({ id, description: data.description })))
  if (problems.length) throw new Error(`Page descriptions are not publishable:\n${problems.join('\n')}`)
  const rank = (id: string) => (id === 'index' ? '' : id)
  return entries
    .sort((a, b) => (rank(a.id) < rank(b.id) ? -1 : 1))
    .map((entry) => {
      // Every page has a description: the check above fails without one.
      const { title, description = '' } = entry.data
      return { entry, title, description, url: pageUrl(entry.id, import.meta.env.BASE_URL, import.meta.env.SITE) }
    })
}
