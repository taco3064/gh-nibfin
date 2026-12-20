// The check of the docs pages' descriptions, which search results and link
// previews show: each page has one, of 100 to 160 characters, and no two pages
// share the same text. The site build fails on any problem.
export interface DescribedPage {
  id: string
  description?: string
}

const shortest = 100
const longest = 160

export function descriptionProblems(pages: DescribedPage[]): string[] {
  const problems: string[] = []
  const owners = new Map<string, string[]>()
  for (const { id, description } of pages) {
    const text = description?.trim()
    if (!text) {
      problems.push(`${id}: no description`)
      continue
    }
    const length = [...text].length
    if (length < shortest || length > longest) {
      problems.push(`${id}: the description has ${length} characters, not ${shortest} to ${longest}`)
    }
    owners.set(text, [...(owners.get(text) ?? []), id])
  }
  for (const ids of owners.values()) {
    if (ids.length > 1) problems.push(`${ids.join(', ')}: the same description`)
  }
  return problems
}
