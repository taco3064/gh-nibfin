import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

describe('wrangler.jsonc', () => {
  const text = readFileSync(fileURLToPath(new URL('wrangler.jsonc', import.meta.url).href), 'utf8')
  const config = JSON.parse(text.replace(/^\s*\/\/.*$/gm, '')) as {
    routes?: { pattern: string; custom_domain?: boolean }[]
    workers_dev?: boolean
  }

  it('serves the Worker at the Custom Domain live.nibfin.com', () => {
    expect(config.routes).toEqual([{ pattern: 'live.nibfin.com', custom_domain: true }])
  })

  it('keeps the workers.dev URL enabled next to the route', () => {
    expect(config.workers_dev).toBe(true)
  })
})
