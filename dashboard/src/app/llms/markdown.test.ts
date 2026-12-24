// The HTML here has the shapes Starlight and Expressive Code render.

import { describe, expect, it } from 'vitest'

import { htmlToMarkdown } from './markdown'

const url = 'https://example.com/site/page/'
const convert = (html: string) => htmlToMarkdown(html, url)

describe('htmlToMarkdown', () => {
  it('writes a heading with its anchor and drops the anchor link', () => {
    const html =
      '<div class="sl-heading-wrapper level-h2"><h2 id="add-a-station">Add a <code>station</code></h2>' +
      '<a class="sl-anchor-link" href="#add-a-station"><span aria-hidden="true"><svg></svg></span><span class="sr-only">Section titled “Add a station”</span></a></div>'
    expect(convert(html)).toBe('## Add a `station` {#add-a-station}')
  })

  it('writes a card as its title and body', () => {
    const html =
      '<article class="card sl-flex"><p class="title sl-flex"><svg></svg> <span>Title</span></p><div class="body"><p>Body <a href="../x/#y">link</a>.</p></div></article>'
    expect(convert(html)).toBe('**Title**\n\nBody [link](https://example.com/site/x/#y).')
  })

  it('writes a link card as a linked title and its description', () => {
    const html =
      '<div class="sl-link-card"><span class="sl-flex stack"><a href="quick-start/"><span class="title">Try it</span></a><span class="description">Run it.</span></span><svg></svg></div>'
    expect(convert(html)).toBe('[Try it](https://example.com/site/page/quick-start/): Run it.')
  })

  it('writes an aside as a quote under its title', () => {
    const html =
      '<aside aria-label="Note" class="starlight-aside"><p class="starlight-aside__title" aria-hidden="true"><svg></svg>Note</p><div class="starlight-aside__content"><p>Keep it.</p></div></aside>'
    expect(convert(html)).toBe('> **Note**\n>\n> Keep it.')
  })

  it('writes each tab panel under its label', () => {
    const html =
      '<starlight-tabs><div class="tablist-wrapper"><ul role="tablist"><li><a role="tab" id="tab-0">Windows</a></li><li><a role="tab" id="tab-1">Linux</a></li></ul></div>' +
      '<div role="tabpanel" aria-labelledby="tab-0"><p>One.</p></div><div role="tabpanel" aria-labelledby="tab-1" hidden><p>Two.</p></div></starlight-tabs><script>x()</script>'
    expect(convert(html)).toBe('**Windows**\n\nOne.\n\n**Linux**\n\nTwo.')
  })

  it('writes a code frame as a fenced block without its caption and copy button', () => {
    const html =
      '<div class="expressive-code"><link rel="stylesheet" href="a.css"><figure class="frame"><figcaption class="header"><span class="sr-only">Terminal window</span></figcaption>' +
      '<pre data-language="sh"><code><div class="ec-line"><div class="code"><span>cd a</span></div></div><div class="ec-line"><div class="code">\n</div></div><div class="ec-line"><div class="code"><span>ls</span></div></div></code></pre>' +
      '<div class="copy"><button>Copy</button></div></figure></div>'
    expect(convert(html)).toBe('```sh\ncd a\n\nls\n```')
  })

  it('writes tables, images and details', () => {
    const html =
      '<table><thead><tr><th>A</th></tr></thead><tbody><tr><td>1</td></tr></tbody></table><img src="/site/a.webp" alt="A view"><details><summary>More</summary><p>Text.</p></details>'
    expect(convert(html)).toBe('| A |\n| - |\n| 1 |\n\n![A view](https://example.com/site/a.webp)\n\n**More**\n\nText.')
  })

  it('writes a table without padding its columns, keeping words and links', () => {
    const html =
      '<table><thead><tr><th>Command</th><th>What it does</th></tr></thead>' +
      '<tbody><tr><td><a href="../x/">run</a></td><td>Runs a much longer thing.</td></tr><tr><td>ls</td><td></td></tr></tbody></table>'
    expect(convert(html)).toBe(
      '| Command | What it does |\n| - | - |\n| [run](https://example.com/site/x/) | Runs a much longer thing. |\n| ls | |',
    )
  })

  it('keeps each component’s text as its own block, inside an island or a list', () => {
    const text = (value: string) => `<div data-llms-text="${value}"></div>`
    expect(convert(`<astro-island>${text('- a&#10;- b')}</astro-island>\n${text('**c**')}`)).toBe('- a\n- b\n\n**c**')
    expect(convert(`<ol><li><p>Step.</p>${text('one&#10;two')}</li></ol>`)).toBe('1. Step.\n\n   one\n   two')
  })
})
