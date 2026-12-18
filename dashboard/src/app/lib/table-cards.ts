import type { Element, ElementContent } from 'hast'

// A build step of the site's Markdown pipeline (Sätteri, hast side) that lets
// CSS show a wide table as one card per row on a phone (styles/table-cards.css).
// CSS cannot copy a column's name into the cells below it, so a table with
// three or more columns is marked with data-cards and each of its body cells
// with data-label, the plain text of its column header. A cell under an empty
// header gets no label: it reads as the card's heading. Tables of one or two
// columns stay as they are.

// Context is the part of Sätteri's visitor context the plugin uses.
interface Context {
  textContent(node: Readonly<Element>): string
  setProperty(node: Readonly<Element>, key: string, value: unknown): void
}

// elements lists the child elements of node with one of the tag names.
function elements(node: Readonly<Element>, ...tags: string[]): Element[] {
  return node.children.filter((c: ElementContent): c is Element => c.type === 'element' && tags.includes(c.tagName))
}

export const tableCards = {
  name: 'nibfin-table-cards',
  element: {
    filter: ['table'],
    visit(table: Readonly<Element>, ctx: Context) {
      const [header] = elements(table, 'thead').flatMap((head) => elements(head, 'tr'))
      if (!header) return
      const labels = elements(header, 'th', 'td').map((cell) => ctx.textContent(cell).trim())
      if (labels.length < 3) return
      ctx.setProperty(table, 'dataCards', '')
      for (const row of elements(table, 'tbody').flatMap((body) => elements(body, 'tr'))) {
        elements(row, 'th', 'td').forEach((cell, i) => {
          if (labels[i]) ctx.setProperty(cell, 'dataLabel', labels[i])
        })
      }
    },
  },
}
