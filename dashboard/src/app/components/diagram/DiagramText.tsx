import { diagramItemText } from './itemText'
import type { DescribedNode } from './layout'

export interface DiagramTextProps {
  // items are the described nodes, in reading order.
  items: DescribedNode[]
  // kindsTitle names the kinds of an item that has any.
  kindsTitle?: string
  // lanes says the groups are lanes, so an item reads "Lane:", not "Group:".
  lanes?: boolean
}

/**
 * The text alternative of a site figure: a visually hidden ordered list with
 * every node once, its labels, kinds, group or lane and hand-offs. Diagram
 * renders it, and so does a figure with its own presentation (#476), so both
 * read the same way.
 */
export function DiagramText({ items, kindsTitle, lanes }: DiagramTextProps) {
  return (
    <ol className="sr-only">
      {items.map((item) => (
        <li key={item.id}>{diagramItemText(item, { kindsTitle, lanes })}</li>
      ))}
    </ol>
  )
}
