import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

import config from '@/../vite.config'
import { buildCardStrings, staticStrings } from './card-strings'

const commands = JSON.parse(readFileSync(fileURLToPath(new URL('../app/data/commands.json', import.meta.url)), 'utf8')) as { path: string; short: string; long?: string }[]

describe('the string table', () => {
  it('takes the text of the resume command from the command definition', () => {
    const resume = commands.find((c) => c.path === 'resume')!
    const table = buildCardStrings(commands)
    expect(table['command.resume.short']).toBe(resume.short)
    expect(table['command.resume.long']).toBe(resume.long)
    expect(Object.keys(table)).toHaveLength(Object.keys(staticStrings).length + 2)
  })

  it('holds a non-empty English text for every key', () => {
    for (const [key, text] of Object.entries(buildCardStrings(commands))) expect(text, key).not.toBe('')
  })

  it('names the values from the data in braces only', () => {
    for (const [key, text] of Object.entries(staticStrings)) expect(text.replace(/\{\w+\}/g, ''), key).not.toMatch(/[{}]/)
  })
})

describe('the strings tag', () => {
  it('writes the table into the head as JSON that parses to exactly the table', async () => {
    const resolved = typeof config === 'function' ? await config({ mode: 'mcp-app', command: 'build' }) : await config
    const found = (resolved.plugins ?? []).flat().find((p) => p && 'name' in p && p.name === 'nibfin-mcp-app-strings')
    const hook = found && typeof found === 'object' && 'transformIndexHtml' in found ? found.transformIndexHtml : undefined
    const fn = typeof hook === 'function' ? hook : hook && 'handler' in hook ? hook.handler : undefined
    const tags = await (fn as unknown as () => Promise<{ tag: string; attrs: Record<string, string>; children: string; injectTo: string }[]>)()
    expect(tags).toHaveLength(1)
    expect(tags[0]).toMatchObject({ tag: 'script', attrs: { type: 'application/json', id: 'nibfin-mcp-app-strings' }, injectTo: 'head' })
    expect(tags[0].children).not.toContain('<')
    expect(JSON.parse(tags[0].children)).toEqual(buildCardStrings(commands))
  })

  it('is part of both MCP App builds', async () => {
    for (const mode of ['mcp-app', 'mcp-app-screenshots']) {
      const resolved = typeof config === 'function' ? await config({ mode, command: 'build' }) : await config
      expect((resolved.plugins ?? []).flat().some((p) => !!p && typeof p === 'object' && 'name' in p && p.name === 'nibfin-mcp-app-strings')).toBe(true)
    }
  })
})
