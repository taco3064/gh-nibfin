import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

import config from '@/../vite.config'
import { buildCardStrings } from '@/lib/card-strings'

import { contractVersion } from './contract'
import { runnableCommands } from './mcp-source'
import { checkPage, maxLineLength, maxPageBytes, maxTableLength, paymentTexts } from './page-check'

const meta = `<meta name="nibfin-mcp-app-contract" content="${contractVersion}">`
const table = (text: string) => `<script type="application/json" id="nibfin-mcp-app-strings">${text}</script>`
const comment = "<!-- Nibfin's in-chat status view. Source: https://github.com/taco3064/gh-nibfin, dashboard/src/mcp-app -->"
const page = ({ note = comment, script = '// src/mcp-app/main.tsx\nstart()', head = `${meta}\n${table('{"a":"b"}')}` } = {}) =>
  `<!doctype html>\n${note}\n<html>\n<head>\n<script>\n${script}\n</script>\n${head}\n</head>\n<body></body>\n</html>\n`

const check = (html: string) => checkPage(html, contractVersion)

describe('the limits of the published page', () => {
  it('passes a page within them, with a long embedded image', () => {
    expect(check(page({ script: `// src/a.ts\nconst logo = "data:image/png;base64,${'A'.repeat(maxLineLength * 2)}"` }))).toEqual([])
  })

  it.each([
    ['a page too large', page({ script: `// src/a.ts\n${'x\n'.repeat(maxPageBytes / 2)}` }), /bytes/],
    ['a line too long', page({ script: `// src/a.ts\n${'x'.repeat(maxLineLength + 1)}` }), /characters long/],
    ['a minified script', page({ script: 'start()' }), /names no module/],
    ['zod', page({ script: '// node_modules/zod/v4/core/core.js\nx' }), /holds the module node_modules\/zod/],
    ['the MCP SDK', page({ script: '// node_modules/@modelcontextprotocol/ext-apps/dist/src/app.js\nx' }), /holds the module/],
    ['no source comment', page({ note: '' }), /where the source/],
    ['a longer repository name', page({ note: comment.replace('gh-nibfin,', 'gh-nibfin-other,') }), /where the source/],
    ['the address inside another URL', page({ note: comment.replace('https://', 'https://example.com/?u=https://') }), /where the source/],
    ['no contract tag', page({ head: table('{}') }), /contract tag/],
    ['an old contract tag', page({ head: `${meta.replace(`"${contractVersion}"`, '"1"')}${table('{}')}` }), /contract tag/],
    ['no string table', page({ head: meta }), /no nibfin-mcp-app-strings/],
    ['a string table that is no JSON', page({ head: `${meta}${table('{')}` }), /not valid JSON/],
    ['a string table too long', page({ head: `${meta}${table(`[\n${'1,\n'.repeat(maxTableLength / 3)}1]`)}` }), /string table is \d+ characters/],
    ['a script that ends the head early', page({ script: "// src/a.ts\nx = '</head>'" }), /contract tag/],
  ])('names %s', (_name, html, problem) => {
    expect(check(html)).toEqual(expect.arrayContaining([expect.stringMatching(problem)]))
  })

  it.each(paymentTexts)('names the text %s in any letter case', (text) => {
    expect(check(page({ script: `// src/a.ts\n"${text.toUpperCase()}"` }))).toEqual([`the page contains the text "${text}"`])
  })
})

describe('the command data of the view', () => {
  it('gives the view the same commands and strings as the whole definition', async () => {
    const file = fileURLToPath(new URL('../app/data/commands.json', import.meta.url))
    const source = readFileSync(file, 'utf8')
    const all = JSON.parse(source)
    const resolved = typeof config === 'function' ? await config({ mode: 'mcp-app', command: 'build' }) : await config
    const plugin = (resolved.plugins ?? []).flat().find((p) => p && 'name' in p && p.name === 'nibfin-mcp-app-commands')
    const transform = (plugin as unknown as { transform: (code: string, id: string) => { code: string } | undefined }).transform
    const reduced = JSON.parse(transform(source, file)!.code)
    expect(reduced.length).toBeLessThan(all.length)
    expect(runnableCommands(reduced)).toEqual(runnableCommands(all))
    expect(buildCardStrings(reduced)).toEqual(buildCardStrings(all))
    expect(transform(source, '/src/app/data/other.json')).toBeUndefined()
  })
})
