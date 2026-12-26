import type { Element, Nodes } from 'hast'
import { fromHtml } from 'hast-util-from-html'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { connectorDirectoryUrl, marketplaceUrl } from '@/app/lib/store-links'

import { StoreBadges } from './StoreBadges'
import { storeBadgesText } from './StoreBadges.text'

const tree = fromHtml(renderToStaticMarkup(<StoreBadges />), { fragment: true })

const anchors = (node: Nodes): Element[] => [
  ...(node.type === 'element' && node.tagName === 'a' ? [node] : []),
  ...('children' in node ? node.children.flatMap(anchors) : []),
]

const textOf = (node: Nodes): string => (node.type === 'text' ? node.value : 'children' in node ? node.children.map(textOf).join('') : '')

describe('StoreBadges', () => {
  it('shows each listing by its short name, with its full name as tooltip and accessible name', () => {
    expect(anchors(tree).map((a) => [textOf(a), a.properties.title, a.properties.ariaLabel, a.properties.href])).toEqual([
      ['Claude', 'Claude connector directory', 'Claude connector directory', connectorDirectoryUrl],
      ['GitHub', 'GitHub Marketplace', 'GitHub Marketplace', marketplaceUrl],
    ])
    expect(textOf(tree)).toBe('Available onClaudeGitHub')
  })

  it('links both listings once in the text version', () => {
    expect(storeBadgesText()).toBe(`Available on [Claude connector directory](${connectorDirectoryUrl}) and [GitHub Marketplace](${marketplaceUrl})`)
  })
})
