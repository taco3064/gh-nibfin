import { edgeText, type DescribedNode } from './layout'

export interface DiagramItemTextOptions {
  // kindsTitle names the kinds of an item that has any.
  kindsTitle?: string
  // lanes says the groups are lanes, so an item reads "Lane:", not "Group:".
  lanes?: boolean
}

/**
 * One node of a figure as sentences: its title and detail, labels, kinds,
 * group or lane and hand-offs. The figure's hidden list on the page and the
 * site's text version both use it, so they read the same.
 */
export function diagramItemText(item: DescribedNode, { kindsTitle = 'Kinds', lanes = false }: DiagramItemTextOptions = {}): string {
  return [
    sentence(item.detail ? `${item.title}: ${item.detail}` : item.title),
    item.badges.length > 0 ? ` Labels: ${item.badges.join(', ')}.` : '',
    item.kinds ? ` ${kindsTitle}: ${item.kinds.join('; ')}.` : '',
    item.group ? ` ${lanes ? 'Lane' : 'Group'}: ${item.group}.` : '',
    item.edges.length > 0 ? ` Leads ${item.edges.map(edgeText).join(', ')}.` : '',
  ].join('')
}

// sentence ends text with a full stop unless it already ends with one.
function sentence(text: string): string {
  return /[.!?]$/.test(text) ? text : `${text}.`
}
