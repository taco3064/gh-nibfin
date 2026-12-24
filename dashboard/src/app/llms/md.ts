// The Markdown the site's text version (llms-full.txt) is made of: small mdast
// builders and the one serializer, so text from data and text from a rendered
// page are escaped the same way.

import type { Code, Heading, List, Paragraph, PhrasingContent, RootContent, Table } from 'mdast'
import { gfmToMarkdown } from 'mdast-util-gfm'
import { toMarkdown, type Handle } from 'mdast-util-to-markdown'

/** textAttribute marks the element that stands for a component in the rendered page. */
export const textAttribute = 'data-llms-text'

// Inline is a paragraph's content; a plain string is literal text.
export type Inline = string | PhrasingContent | (string | PhrasingContent)[]

const inline = (value: Inline): PhrasingContent[] =>
  (Array.isArray(value) ? value : [value]).map((v) => (typeof v === 'string' ? { type: 'text', value: v } : v))

export const code = (value: string): PhrasingContent => ({ type: 'inlineCode', value })

export const strong = (value: Inline): PhrasingContent => ({ type: 'strong', children: inline(value) })

export const link = (label: Inline, url: string): PhrasingContent => ({ type: 'link', url, children: inline(label) })

export const paragraph = (value: Inline): Paragraph => ({ type: 'paragraph', children: inline(value) })

export const list = (items: Inline[], ordered = false): List => ({
  type: 'list',
  ordered,
  spread: false,
  children: items.map((item) => ({ type: 'listItem', spread: false, children: [paragraph(item)] })),
})

export const codeBlock = (value: string, lang?: string): Code => ({ type: 'code', lang, value })

export const table = (columns: string[], rows: Inline[][]): Table => ({
  type: 'table',
  children: [columns, ...rows].map((row) => ({
    type: 'tableRow',
    children: row.map((cell) => ({ type: 'tableCell', children: inline(cell) })),
  })),
})

// heading writes a section heading with the anchor the site gives it, as
// "## Label {#anchor}". The anchor is written as it is, never escaped.
export const heading = (depth: Heading['depth'], label: string, anchor?: string): Heading => ({
  type: 'heading',
  depth,
  children: [...inline(label), ...(anchor ? [{ type: 'html' as const, value: ` {#${anchor}}` }] : [])],
})

// LlmsText is Markdown that is already written: a component's text equivalent
// placed inside a converted page. It is a block of its own, so it never joins
// the text around it.
export interface LlmsText {
  type: 'llmsText'
  value: string
}

const llmsText: Handle = (node: LlmsText) => node.value

/** serialize writes Markdown blocks, with no trailing newline. */
export function serialize(children: RootContent[]): string {
  return toMarkdown(
    { type: 'root', children },
    {
      bullet: '-',
      rule: '-',
      fences: true,
      resourceLink: true,
      // Table columns are not padded to one width: nibfin-core's docs tools
      // refuse a file over a size limit, and the padding counted toward it.
      extensions: [gfmToMarkdown({ tablePipeAlign: false })],
      handlers: { llmsText } as Record<string, Handle>,
    },
  ).trimEnd()
}
