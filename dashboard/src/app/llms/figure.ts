// The text of a figure drawn by Diagram: its title and description, the legend
// of kinds and every node in reading order, as the page's hidden list says it.

import { diagramItemText } from '@/app/components/diagram/itemText'
import { describeDiagram, layoutDiagram, type DiagramSpec } from '@/app/components/diagram/layout'
import type { RootContent } from 'mdast'

import { list, paragraph, strong } from './md'

export interface FigureOptions {
  // The same choices the figure passes to Diagram, which decide the order.
  layout?: 'responsive' | 'vertical'
  readingOrder?: 'placement' | 'spec'
}

export function figureBlocks(
  spec: DiagramSpec,
  caption: { title: string; description: string },
  { layout = 'responsive', readingOrder = 'placement' }: FigureOptions = {},
): RootContent[] {
  const order =
    readingOrder === 'spec' ? { order: spec.nodes.map((n) => n.id) } : layoutDiagram(spec, layout === 'vertical' ? 'TB' : 'LR')
  const lanes = (spec.groupStyle ?? 'frames') === 'lanes'
  const kindsTitle = spec.kindsTitle ?? 'Kinds'
  const kinds = spec.kinds ?? []
  return [
    paragraph(strong(caption.title)),
    paragraph(caption.description),
    ...(kinds.length
      ? [paragraph(`${kindsTitle}:`), list(kinds.map((k) => (k.description ? `${k.title}: ${k.description}` : k.title)))]
      : []),
    list(
      describeDiagram(spec, order).map((item) => diagramItemText(item, { kindsTitle, lanes })),
      true,
    ),
  ]
}
