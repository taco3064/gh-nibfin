// What the build output tests expect of the site: each docs page as its
// frontmatter names it, at its URL under the build's WEBSITE_SITE and
// WEBSITE_BASE.

import { readdirSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { pageUrl } from './url'

const docs = fileURLToPath(new URL('../content/docs', import.meta.url))

export const site = process.env.WEBSITE_SITE || 'https://taco3064.github.io'
export const base = process.env.WEBSITE_BASE || '/gh-nibfin/'

export function docsSources() {
  return readdirSync(docs, { recursive: true, encoding: 'utf8' })
    .filter((f) => /\.mdx?$/.test(f))
    .map((file) => {
      const source = readFileSync(`${docs}/${file}`, 'utf8')
      const field = (name: string) => new RegExp(`^${name}: (.*)$`, 'm').exec(source)?.[1].replace(/^"(.*)"$/, '$1') ?? ''
      const id = file.replaceAll('\\', '/').replace(/\.mdx?$/, '')
      return { id, source, url: pageUrl(id, base, site), title: field('title'), description: field('description'), searchTitle: field('searchTitle') }
    })
}
