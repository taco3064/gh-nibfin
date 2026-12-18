import { satteri } from '@astrojs/markdown-satteri'
import { describe, expect, it } from 'vitest'

import { tableCards } from './table-cards'

// The plugin runs in the site's real Markdown processor.
async function render(markdown: string): Promise<string> {
  const renderer = await satteri({ hastPlugins: [tableCards] }).createRenderer({})
  return (await renderer.render(markdown)).code
}

const tags = (html: string, tag: string) => [...html.matchAll(new RegExp(`<${tag}(?=[ >])[^>]*>`, 'g'))].map((m) => m[0])

describe('tableCards', () => {
  it('marks a table of three columns and labels each body cell with its column name', async () => {
    const html = await render(
      ['| Who | **What** `it` [does](#x) | A \\| B |', '| --- | --- | --- |', '| a | b | c |', '| d | e | f |'].join('\n'),
    )
    expect(tags(html, 'table')).toEqual(['<table data-cards="">'])
    const row = ['<td data-label="Who">', '<td data-label="What it does">', '<td data-label="A | B">']
    expect(tags(html, 'td')).toEqual([...row, ...row])
    for (const th of tags(html, 'th')) expect(th).not.toContain('data-label')
  })

  it('gives no label under an empty header', async () => {
    const html = await render(['| | Before | After |', '| --- | --- | --- |', '| Speed | slow | fast |'].join('\n'))
    expect(tags(html, 'td')).toEqual(['<td>', '<td data-label="Before">', '<td data-label="After">'])
  })

  it('leaves a table of two columns alone', async () => {
    const html = await render(['| A | B |', '| --- | --- |', '| a | b |'].join('\n'))
    expect(html).not.toContain('data-')
  })
})
