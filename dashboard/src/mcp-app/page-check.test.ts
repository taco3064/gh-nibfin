import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

import config from '@/../vite.config'
import { buildCardStrings } from '@/lib/card-strings'

import { contractVersion } from './contract'
import { runnableCommands } from './mcp-source'
import { checkPage, imageTexts, maxLineLength, maxPageBytes, maxTableLength, paymentTexts, paymentWords } from './page-check'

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

  it.each(paymentWords)('names the whole word %s in any letter case', (word) => {
    expect(check(page({ script: `// src/a.ts\ncard.${word.toUpperCase()} = 1` }))).toEqual([`the page contains the word "${word}"`])
  })

  it.each(imageTexts)('names %s inside the text of an embedded image', (text) => {
    const mixed = text[0].toUpperCase() + text.slice(1)
    const script = `// src/a.ts\nconst logo = "data:image/png;base64,AAAA${mixed}AAAA"`
    expect(check(page({ script }))).toEqual([`an embedded image contains the text "${text}"`])
  })

  it('allows a name that only holds a card word', () => {
    expect(check(page({ script: '// src/a.ts\nconst cvClass = cvc2 + xcvv' }))).toEqual([])
  })
})

// The plugin of the view's build with this name, as the config gives it.
const viewPlugin = async (name: string) => {
  const resolved = typeof config === 'function' ? await config({ mode: 'mcp-app', command: 'build' }) : await config
  const plugin = (resolved.plugins ?? []).flat().find((p) => p && 'name' in p && p.name === name)
  return plugin as unknown as { transform: (code: string, id: string) => { code: string } | undefined }
}

describe('the placeholder rule of the view', () => {
  it('no longer names the Apple Pay button, and leaves other styles alone', async () => {
    const { transform } = await viewPlugin('nibfin-mcp-app-placeholder-rule')
    const css = (condition: string) => `@supports ${condition} {\n  ::placeholder {\n    color: currentColor;\n  }\n}`
    const generated = css('(not ((-webkit-appearance: -apple-pay-button))) or (contain-intrinsic-size: 1px)')
    expect(transform(generated, '/src/mcp-app/mcp-app.css')!.code).toBe(css('(contain-intrinsic-size: 1px)'))
    const other = css('(color: red)')
    expect(transform(other, '/src/mcp-app/mcp-app.css')!.code).toBe(other)
    expect(transform(generated, '/src/mcp-app/App.tsx')).toBeUndefined()
  })
})

describe('the command data of the view', () => {
  it('gives the view the same commands and strings as the whole definition', async () => {
    const file = fileURLToPath(new URL('../app/data/commands.json', import.meta.url))
    const source = readFileSync(file, 'utf8')
    const all = JSON.parse(source)
    const { transform } = await viewPlugin('nibfin-mcp-app-commands')
    const reduced = JSON.parse(transform(source, file)!.code)
    expect(reduced.length).toBeLessThan(all.length)
    expect(runnableCommands(reduced)).toEqual(runnableCommands(all))
    expect(buildCardStrings(reduced)).toEqual(buildCardStrings(all))
    expect(transform(source, '/src/app/data/other.json')).toBeUndefined()
  })
})
