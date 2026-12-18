// The files the site build writes. CI builds before it tests, so they must be
// there; a local run without a build skips.

import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

import { checkLlmsFull } from './format'
import { docsSources } from './testing'

const index = fileURLToPath(new URL('../../../dist-site/llms.txt', import.meta.url))
const full = fileURLToPath(new URL('../../../dist-site/llms-full.txt', import.meta.url))

const pages = docsSources()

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
