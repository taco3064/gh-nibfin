// Test helpers: a React root that runs effects without a browser, a fake data
// source, and the text of rendered markup. The unit tests run in Node with no
// DOM library, so mount gives react-dom just enough of a document to commit
// into. Events are not dispatched: a test calls the handler in an element's
// props.

import type { Nodes } from 'hast'
import { fromHtml } from 'hast-util-from-html'
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { vi } from 'vitest'

import type { DataSource } from '@/lib/data-source'

// fakeMedia stands in for a media element: a test spies on play to see that it
// was called, or to make it reject, and on focus to see how focus was asked for.
export const fakeMedia = {
  focus: (_options?: FocusOptions): void => {},
  play: (): Promise<void> => Promise.resolve(),
}

class FakeNode {
  childNodes: FakeNode[] = []
  parentNode: FakeNode | null = null
  attributes: Record<string, string> = {}
  style = { setProperty: () => {} }
  namespaceURI = 'http://www.w3.org/1999/xhtml'
  nodeType: number
  nodeName: string
  data: string
  constructor(nodeType: number, nodeName: string, data = '') {
    this.nodeType = nodeType
    this.nodeName = nodeName
    this.data = data
  }

  get tagName() {
    return this.nodeName
  }

  get ownerDocument() {
    return fakeDocument
  }

  get firstChild() {
    return this.childNodes[0] ?? null
  }

  get textContent(): string {
    return this.nodeType === 3 ? this.data : this.childNodes.map((c) => c.textContent).join('')
  }

  set textContent(text: string) {
    this.childNodes = text === '' ? [] : [new FakeNode(3, '#text', text)]
  }

  set nodeValue(text: string) {
    this.data = text
  }

  appendChild(child: FakeNode) {
    return this.insertBefore(child, null)
  }

  insertBefore(child: FakeNode, before: FakeNode | null) {
    child.parentNode?.removeChild(child)
    child.parentNode = this
    this.childNodes.splice(before ? this.childNodes.indexOf(before) : this.childNodes.length, 0, child)
    return child
  }

  removeChild(child: FakeNode) {
    this.childNodes.splice(this.childNodes.indexOf(child), 1)
    child.parentNode = null
    return child
  }

  setAttribute(name: string, value: string) {
    this.attributes[name] = String(value)
  }

  removeAttribute(name: string) {
    delete this.attributes[name]
  }

  addEventListener() {}
  removeEventListener() {}
  focus(options?: FocusOptions) {
    fakeMedia.focus(options)
  }

  play() {
    return fakeMedia.play()
  }
}

const fakeDocument = {
  nodeType: 9,
  activeElement: null,
  createElement: (tag: string) => new FakeNode(1, tag.toUpperCase()),
  createElementNS: (_: string, tag: string) => new FakeNode(1, tag),
  createTextNode: (text: string) => new FakeNode(3, '#text', text),
  addEventListener: () => {},
  removeEventListener: () => {},
}

type Props = Record<string, unknown>

export interface Mounted {
  text: () => string
  // all returns the props of every element that matches, in document order.
  all: (match: (tag: string, props: Props) => boolean) => Props[]
  unmount: () => Promise<void>
}

// mount renders node and waits for its effects and settled promises.
export async function mount(node: ReactNode): Promise<Mounted> {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('window', { document: fakeDocument, HTMLIFrameElement: class {} })
  vi.stubGlobal('document', fakeDocument)
  const container = new FakeNode(1, 'DIV')
  const root = createRoot(container as unknown as Element)
  await act(async () => root.render(node))
  return {
    text: () => container.textContent,
    all: (match) => {
      const found: Props[] = []
      const walk = (n: FakeNode) => {
        const key = Object.keys(n).find((k) => k.startsWith('__reactProps'))
        if (key) {
          const props = (n as unknown as Record<string, Props>)[key]
          if (match(n.nodeName.toLowerCase(), props)) found.push(props)
        }
        n.childNodes.forEach(walk)
      }
      walk(container)
      return found
    },
    unmount: () => act(async () => root.unmount()),
  }
}

// fakeSource is a data source whose methods fail a test that calls one it
// did not expect. It has no live stream unless given one.
export function fakeSource(over: Partial<DataSource> = {}): DataSource {
  const unexpected = (name: string) => () => Promise.reject(new Error(`unexpected ${name}`))
  return {
    commands: unexpected('commands'),
    readStatus: unexpected('readStatus'),
    plan: unexpected('plan'),
    apply: unexpected('apply'),
    dropPlan: unexpected('dropPlan'),
    sendCode: unexpected('sendCode'),
    changeIssues: unexpected('changeIssues'),
    jobLog: unexpected('jobLog'),
    ...over,
  }
}

// text returns the text of rendered markup with its entities decoded. Tags and
// comments add nothing.
export function text(html: string): string {
  const read = (n: Nodes): string => (n.type === 'text' ? n.value : 'children' in n ? n.children.map(read).join('') : '')
  return read(fromHtml(html, { fragment: true }))
}
