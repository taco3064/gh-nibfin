import { readdirSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it, vi } from 'vitest'

import commands from '@/app/data/commands.json'
import { sampleChangelog as changelog } from '@/app/lib/changelog-sample'
import { caseSummary, selfRepairCase as steps } from '@/app/lib/self-repair-case'

import { equivalents } from './equivalents'
import { checkLlmsFull, pageBlock } from './format'

// The live address is a build setting that exists only in Astro's build.
vi.mock('@/app/lib/live-url', () => ({ liveUrl: 'wss://example.com/live' }))

const docs = fileURLToPath(new URL('../content/docs', import.meta.url))
const pages = readdirSync(docs, { recursive: true, encoding: 'utf8' }).filter((f) => f.endsWith('.mdx'))

// The components the pages import, each as its export name and module.
const imported = new Map<string, string>()
for (const file of pages) {
  const source = readFileSync(`${docs}/${file}`, 'utf8')
  for (const [, names, module] of source.matchAll(/^import\s+\{([^}]*)\}\s+from\s+'@\/app\/components\/([^']+)'/gm)) {
    for (const name of names.split(',')) if (name.trim()) imported.set(name.trim(), module)
  }
}

const modules = import.meta.glob<Record<string, unknown>>('../components/**/*.tsx')
const props = { commands, changelog, steps, summary: caseSummary() }
const page = { url: 'https://example.com/a/', title: 'A', description: 'About A.' }

describe('component text equivalents', () => {
  it('reads the components the pages import', () => {
    expect(imported.size).toBeGreaterThan(0)
  })

  it.each([...imported])('%s has a text equivalent', async (name, module) => {
    const entry = equivalents[name]
    expect(entry, `${name} is missing from equivalents.ts`).toBeDefined()
    const exports = await modules[`../components/${module}.tsx`]()
    expect(entry.component).toBe(exports[name])
    const text = entry.text(props, { pageUrl: page.url })
    expect(text.trim()).not.toBe('')
    expect(checkLlmsFull(pageBlock(page, text), [page])).toEqual([])
  })

  it('gives the command reference the anchors the page renders', () => {
    const text = equivalents.CommandReference.text(props, { pageUrl: page.url })
    expect(text).toContain('## gh nibfin station add {#station-add}')
    expect(text).toContain('### Arguments {#station-add-arguments}')
    expect(text).toContain('### Flags {#station-add-flags}')
  })
})
