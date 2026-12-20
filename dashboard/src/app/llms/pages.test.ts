// Astro's content module is replaced, so this runs without a build.

import { afterEach, describe, expect, it, vi } from 'vitest'

import { docsPages } from './pages'

const entries = vi.hoisted(() => [] as { id: string; data: { title: string; description?: string } }[])
vi.mock('astro:content', () => ({ getCollection: async () => [...entries] }))

const entry = (id: string, description?: string) => ({ id, data: { title: id, description } })

describe('docsPages', () => {
  afterEach(() => {
    entries.length = 0
    vi.unstubAllEnvs()
  })

  it('lists the Home page first, then by id', async () => {
    vi.stubEnv('SITE', 'https://site.test')
    entries.push(entry('b', 'b'.repeat(100)), entry('index', 'i'.repeat(100)), entry('a', 'a'.repeat(100)))
    expect((await docsPages()).map((p) => p.title)).toEqual(['index', 'a', 'b'])
  })

  it('fails the build with every description problem', async () => {
    entries.push(entry('none'), entry('short', 'x'))
    await expect(docsPages()).rejects.toThrow(
      'none: no description\nshort: the description has 1 characters, not 100 to 160',
    )
  })
})
