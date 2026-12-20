import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it, vi } from 'vitest'

import { onRequest, operatingSystem } from '@/app/structured-data'

const targets = fileURLToPath(new URL('../../../scripts/release-targets.sh', import.meta.url))
const names: Record<string, string> = { linux: 'Linux', darwin: 'macOS', windows: 'Windows' }

describe('SoftwareApplication operatingSystem', () => {
  it('names the platforms gh nibfin is released for', () => {
    const list = /^release_targets=\((.*)\)$/m.exec(readFileSync(targets, 'utf8'))![1]
    const released = new Set(list.split(/\s+/).map((t) => names[t.split('/')[0]] ?? t))
    expect(operatingSystem.split(', ').sort()).toEqual([...released].sort())
  })
})

describe('SoftwareApplication middleware', () => {
  it.each([['', 1], ['faq', 0]])('adds the data to the page %j %i times', async (id, times) => {
    vi.stubEnv('SITE', 'https://site.test')
    const route = { id, head: [] as { content: string }[] }
    await onRequest({ locals: { starlightRoute: route } } as never, async () => {})
    expect(route.head.map((t) => JSON.parse(t.content)['@type'])).toEqual(Array(times).fill('SoftwareApplication'))
    vi.unstubAllEnvs()
  })
})
