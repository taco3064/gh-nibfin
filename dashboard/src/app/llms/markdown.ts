// Converts a rendered docs page to the Markdown of llms-full.txt. The HTML is
// first brought to plain elements (Starlight's cards, tabs, asides and code
// frames), then converted.

import type { Element, ElementContent, Root, RootContent as HastContent } from 'hast'
import { fromHtml } from 'hast-util-from-html'
import { toMdast, type Handle } from 'hast-util-to-mdast'
import type { Heading, RootContent } from 'mdast'

import { heading, serialize, textAttribute } from './md'

// The elements that carry no text of the page: code and controls, icons, and
// the heading's own anchor link and the code frame's copy button.
const dropped = new Set(['script', 'style', 'link', 'svg', 'template', 'button'])
const droppedClasses = ['sl-anchor-link', 'copy']

const element = (tagName: string, children: ElementContent[], properties: Element['properties'] = {}): Element => ({
  type: 'element',
  tagName,
  properties,
  children,
})

const classesOf = (node: Element) => (Array.isArray(node.properties.className) ? node.properties.className.map(String) : [])

function find(node: Element | Root, match: (e: Element) => boolean): Element | undefined {
  for (const child of node.children) {
    if (child.type !== 'element') continue
    if (match(child)) return child
    const found = find(child, match)
    if (found) return found
  }
  return undefined
}

function findAll(node: Element, match: (e: Element) => boolean): Element[] {
  return node.children.flatMap((child) => {
    if (child.type !== 'element') return []
    return match(child) ? [child] : findAll(child, match)
  })
}

const byClass = (name: string) => (e: Element) => classesOf(e).includes(name)

function textOf(node: ElementContent): string {
  if (node.type === 'text') return node.value
  return node.type === 'element' ? node.children.map(textOf).join('') : ''
}

const bold = (children: ElementContent[]) => element('p', [element('strong', children)])

// codeOf writes an Expressive Code frame as a plain code block: its title when
// it has one, its language and one line per code line. The window caption for
// screen readers is not part of the code.
function codeOf(frame: Element): ElementContent[] {
  const pre = find(frame, (e) => e.tagName === 'pre')
  if (!pre) return frame.children
  const title = find(frame, byClass('title'))
  const lines = findAll(pre, byClass('ec-line')).map((line) => textOf(line).replace(/\n$/, ''))
  const language = typeof pre.properties.dataLanguage === 'string' ? pre.properties.dataLanguage : ''
  const code = element('code', [{ type: 'text', value: lines.join('\n') }], language ? { className: [`language-${language}`] } : {})
  return [...(title && textOf(title).trim() ? [element('p', title.children)] : []), element('pre', [code])]
}

interface Context {
  // tabs maps a tab's id to its label.
  tabs: Map<string, ElementContent[]>
}

// plain rewrites one node into the elements it stands for.
function plain(node: ElementContent, context: Context): ElementContent[] {
  if (node.type !== 'element') return node.type === 'text' ? [node] : []
  const classes = classesOf(node)
  if (dropped.has(node.tagName) || droppedClasses.some((c) => classes.includes(c))) return []
  const all = (children: ElementContent[]) => children.flatMap((c) => plain(c, context))

  if (classes.includes('expressive-code')) return codeOf(node)
  if (node.properties.role === 'tablist') {
    for (const tab of findAll(node, (e) => e.properties.role === 'tab')) context.tabs.set(String(tab.properties.id), all(tab.children))
    return []
  }
  if (node.properties.role === 'tabpanel') {
    const label = context.tabs.get(String(node.properties.ariaLabelledBy))
    return [...(label ? [bold(label)] : []), ...all(node.children)]
  }
  if (node.tagName === 'aside') {
    const title = String(node.properties.ariaLabel ?? '')
    const body = find(node, byClass('starlight-aside__content'))
    return [element('blockquote', [...(title ? [bold([{ type: 'text', value: title }])] : []), ...all(body?.children ?? node.children)])]
  }
  if (classes.includes('sl-link-card')) {
    const anchor = find(node, (e) => e.tagName === 'a')
    const title = find(node, byClass('title'))
    const description = find(node, byClass('description'))
    if (anchor && title) {
      const link = element('a', all(title.children), { href: anchor.properties.href })
      const rest: ElementContent[] = description ? [{ type: 'text', value: ': ' }, ...all(description.children)] : []
      return [element('p', [link, ...rest])]
    }
  }
  if (classes.includes('card')) {
    const title = find(node, byClass('title'))
    const body = find(node, byClass('body'))
    if (title && body) return [bold(all(title.children).filter((c) => c.type !== 'text' || c.value.trim() !== '')), ...all(body.children)]
  }
  if (node.tagName === 'summary') return [bold(all(node.children))]
  return [{ ...node, children: all(node.children) }]
}

// absolute resolves every link and image against the page's own URL.
function absolute(node: Element | Root, pageUrl: string) {
  for (const child of node.children) {
    if (child.type !== 'element') continue
    for (const key of ['href', 'src'] as const) {
      const value = child.properties[key]
      if (typeof value === 'string') child.properties[key] = new URL(value, pageUrl).href
    }
    absolute(child, pageUrl)
  }
}

const headingHandler: Handle = (state, node: Element) => {
  const id = typeof node.properties.id === 'string' ? node.properties.id : undefined
  const label = textOf(node).replace(/\s+/g, ' ').trim()
  const depth = Number(node.tagName.slice(1)) as Heading['depth']
  // Inline code and links in a heading keep their form.
  const children = state.all(node) as Heading['children']
  const result = heading(depth, label, id)
  result.children = [...children, ...result.children.slice(1)]
  state.patch(node, result)
  return result
}

// property is the name hast gives a data attribute, such as dataLlmsText.
const property = (attribute: string) => attribute.replace(/-(\w)/g, (_, letter: string) => letter.toUpperCase())

const divHandler: Handle = (state, node: Element) => {
  const text = node.properties[property(textAttribute)]
  // A written equivalent is kept as it is; any other wrapper is unwrapped.
  if (typeof text === 'string') return { type: 'llmsText', value: text } as unknown as RootContent
  return state.all(node)
}

/** htmlToMarkdown converts a page's rendered content, with links made absolute against pageUrl. */
export function htmlToMarkdown(html: string, pageUrl: string): string {
  const tree = fromHtml(html, { fragment: true })
  // Parsed HTML holds no MDX nodes, which Sätteri's types add to hast's content.
  const context: Context = { tabs: new Map() }
  const root: Root = { type: 'root', children: tree.children.flatMap((c: HastContent) => (c.type === 'doctype' ? [] : plain(c as ElementContent, context))) }
  absolute(root, pageUrl)
  const mdast = toMdast(root, {
    handlers: { h2: headingHandler, h3: headingHandler, h4: headingHandler, h5: headingHandler, h6: headingHandler, div: divHandler },
  })
  return serialize(mdast.type === 'root' ? mdast.children : [mdast as RootContent])
}
