import { describe, expect, it } from 'vitest'

import { checkLlmsFull, llmsIndex, pageBlock } from './format'
import { pageUrl } from './url'

const page = { url: 'https://example.com/a/', title: 'A', description: 'About A.' }
const problemsOf = (body: string) => checkLlmsFull(pageBlock(page, body), [page])

describe('checkLlmsFull', () => {
  it('accepts a valid block', () => {
    const body = [
      '## Add a station {#add-a-station}',
      'Run `gh nibfin station add <provider>` and `{HOST}`; the result is {plan, result}.',
      '```ts\nimport x from "y"\nconst a = <Card>{value}</Card>\n```',
      '- ```sh\n  export TOKEN=1\n  ```',
      'Add \\<provider> to it.',
    ].join('\n\n')
    expect(problemsOf(body)).toEqual([])
  })

  it('reports a missing page, a repeated one, and a missing delimiter', () => {
    const other = { ...page, url: 'https://example.com/b/' }
    expect(checkLlmsFull(pageBlock(page, 'text'), [page, other])).toEqual([`${other.url}: no page delimiter`])
    expect(checkLlmsFull(pageBlock(page, 'text').repeat(2), [page])).toEqual([`${page.url}: more than one page delimiter`])
    expect(checkLlmsFull('# A\n\nAbout A.\n', [page])).toEqual([`${page.url}: no page delimiter`])
  })

  it('reports a missing title or description', () => {
    const block = pageBlock(page, 'text')
    expect(checkLlmsFull(block.replace('# A\n', ''), [page])[0]).toContain('not followed by "# A"')
    expect(checkLlmsFull(block.replace('About A.', ''), [page])).toEqual([`${page.url}: the description is missing`])
  })

  // A valid file of one page, filled up to the given number of UTF-8 bytes.
  const sized = (bytes: number, fill = 'a') => {
    const size = (text: string) => new TextEncoder().encode(text).byteLength
    const room = bytes - size(pageBlock(page, ''))
    return pageBlock(page, fill.repeat(Math.floor(room / size(fill))) + 'a'.repeat(room % size(fill)))
  }
  const tooLarge = "the file has 327681 bytes, over the limit of 327680; nibfin-core's docs tools refuse a larger file"

  it('accepts a file of exactly the size limit and refuses one byte more', () => {
    expect(checkLlmsFull(sized(327_680), [page])).toEqual([])
    expect(checkLlmsFull(sized(327_681), [page])).toEqual([tooLarge])
  })

  it('counts the size in bytes, not characters, and lists it with other problems', () => {
    const text = sized(327_681, '字')
    expect(text.length).toBeLessThan(327_680)
    const other = { ...page, url: 'https://example.com/b/' }
    expect(checkLlmsFull(text, [page, other])).toEqual([tooLarge, `${other.url}: no page delimiter`])
  })

  it.each([
    ["import Card from '@astrojs/starlight/components'", 'import or export'],
    ['export const a = 1', 'import or export'],
    ['<CardGrid>', 'JSX tag'],
    ['Text </Card> text', 'JSX tag'],
    ["About {ratioText('lines')} times", 'unevaluated expression'],
    ['NT${figure(before.monthlyPlan)}', 'unevaluated expression'],
    ['{version}', 'unevaluated expression'],
    ['{/* note */}', 'unevaluated expression'],
  ])('reports leaked source: %s', (body, problem) => {
    const problems = problemsOf(body)
    expect(problems).toHaveLength(1)
    expect(problems[0]).toContain(problem)
  })
})

describe('llmsIndex', () => {
  it('lists each page with its title, URL and description under the site summary', () => {
    expect(llmsIndex({ title: 'Site', description: 'Summary.' }, [page])).toBe(
      '# Site\n\n> Summary.\n\n## Docs\n\n- [A](https://example.com/a/): About A.\n',
    )
  })
})

describe('pageUrl', () => {
  it('follows the site and base, with index at the root', () => {
    expect(pageUrl('index', '/gh-nibfin/', 'https://example.com')).toBe('https://example.com/gh-nibfin/')
    expect(pageUrl('setup/stations', '/gh-nibfin', 'https://example.com')).toBe('https://example.com/gh-nibfin/setup/stations/')
  })
})
