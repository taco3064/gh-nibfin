// The files the site build writes. CI builds before it tests, so they must be
// there; a local run without a build skips.

import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

import { checkLlmsFull } from './format'
import { pageUrl } from './url'

const docs = fileURLToPath(new URL('../content/docs', import.meta.url))
const index = fileURLToPath(new URL('../../../dist-site/llms.txt', import.meta.url))
const full = fileURLToPath(new URL('../../../dist-site/llms-full.txt', import.meta.url))

const site = process.env.WEBSITE_SITE || 'https://taco3064.github.io'
const base = process.env.WEBSITE_BASE || '/gh-nibfin/'

// Each docs page as its frontmatter names it, at its URL on the site.
const pages = readdirSync(docs, { recursive: true, encoding: 'utf8' })
  .filter((f) => /\.mdx?$/.test(f))
  .map((file) => {
    const source = readFileSync(`${docs}/${file}`, 'utf8')
    const field = (name: string) => new RegExp(`^${name}: (.*)$`, 'm').exec(source)?.[1].replace(/^"(.*)"$/, '$1') ?? ''
    const id = file.replaceAll('\\', '/').replace(/\.mdx?$/, '')
    return { url: pageUrl(id, base, site), title: field('title'), description: field('description') }
  })

const built = existsSync(index) && existsSync(full)
if (!built && !process.env.CI) console.warn('llms.txt output test skipped: run "npm run build" first.')

describe.skipIf(!built && !process.env.CI)('built text version', () => {
  it('lists every docs page in llms.txt', () => {
    const lines = readFileSync(index, 'utf8').split('\n')
    for (const p of pages) expect(lines).toContain(`- [${p.title}](${p.url}): ${p.description}`)
    expect(lines.filter((l) => l.startsWith('- ['))).toHaveLength(pages.length)
  })

  it('holds every docs page in llms-full.txt, without source', () => {
    expect(checkLlmsFull(readFileSync(full, 'utf8'), pages)).toEqual([])
  })
})
