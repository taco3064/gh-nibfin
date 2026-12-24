// The format of llms.txt and llms-full.txt, the site's text version for AI
// agents. nibfin-core's docs tools parse llms-full.txt, so changing its format
// is a contract change.
//
// llms-full.txt holds one block per docs page, blocks separated by a blank
// line:
//
//   <!-- page: https://nibfin.com/setup/stations/ -->
//   # <title>
//
//   <description>
//
//   <body>
//
// The delimiter line holds the page's absolute URL. In the body every section
// heading carries the anchor the site gives it, as "## Add a station
// {#add-a-station}", and no MDX import, JSX or unevaluated expression remains.
// What the page draws as a figure, card or other component is written as
// text.

export interface PageEntry {
  url: string
  title: string
  description: string
}

/** llmsIndex is llms.txt: one line per page with its title, URL and description. */
export function llmsIndex(site: { title: string; description: string }, pages: PageEntry[]): string {
  const lines = pages.map((p) => `- [${p.title}](${p.url}): ${p.description}`)
  return `# ${site.title}\n\n> ${site.description}\n\n## Docs\n\n${lines.join('\n')}\n`
}

/** pageBlock is one page of llms-full.txt. */
export function pageBlock({ url, title, description }: PageEntry, body: string): string {
  return `<!-- page: ${url} -->\n# ${title}\n\n${description}\n\n${body.trim()}\n`
}

// The largest llms-full.txt, in UTF-8 bytes, that nibfin-core's docs tools
// read: they refuse a larger one. It must stay equal to docsMaxBytes in
// nibfin-core's src/worker/docs.ts.
const maxBytes = 320 * 1024

const delimiter = /^<!-- page: (\S+) -->$/
const fence = /^[\s>]*(?:(?:[-*+]|\d+\.)\s+)*(`{3,}|~{3,})/

const leaks: [string, RegExp][] = [
  ['an MDX import or export line', /^(?:import|export)\s/],
  ['a JSX tag', /<\/?[A-Z][A-Za-z0-9.]*(?=[\s/>]|$)/],
  // "{name}", "{call(…)}", "{a.b}", "{'text'}" and "{/* comment */}". A heading
  // anchor, "{#id}", and a shape such as "{plan, result}" are not expressions.
  ['an unevaluated expression', /\{\s*(?:\/\*|\.\.\.|['"`]|[A-Za-z_$][\w$]*\s*(?:[.([}?+*/]|&&|\|\|))/],
]

// prose lists the lines outside code blocks, without inline code and escaped
// characters, each with its line number.
function prose(lines: string[]): [number, string][] {
  const out: [number, string][] = []
  let open = ''
  lines.forEach((line, i) => {
    const mark = fence.exec(line)?.[1]
    if (open) {
      if (mark?.startsWith(open) && line.trim().endsWith(mark)) open = ''
      return
    }
    if (mark) {
      open = mark
      return
    }
    out.push([i + 1, line.replace(/\\./g, '').replace(/(`+)(?:(?!\1).)+\1/g, '')])
  })
  return out
}

/**
 * checkLlmsFull lists what is wrong with llms-full.txt for these pages: a
 * missing or repeated page, a block without its title or description, MDX or
 * JSX source left in the text, and a file too large for the docs tools.
 */
export function checkLlmsFull(text: string, pages: PageEntry[]): string[] {
  const problems: string[] = []
  const bytes = new TextEncoder().encode(text).byteLength
  if (bytes > maxBytes) {
    problems.push(`the file has ${bytes} bytes, over the limit of ${maxBytes}; nibfin-core's docs tools refuse a larger file`)
  }
  const lines = text.split('\n')
  const at = new Map<string, number[]>()
  lines.forEach((line, i) => {
    const url = delimiter.exec(line)?.[1]
    if (url) at.set(url, [...(at.get(url) ?? []), i])
  })
  for (const page of pages) {
    const found = at.get(page.url) ?? []
    if (found.length !== 1) {
      problems.push(found.length ? `${page.url}: more than one page delimiter` : `${page.url}: no page delimiter`)
      continue
    }
    const [i] = found
    if (lines[i + 1] !== `# ${page.title}`) problems.push(`${page.url}: the delimiter is not followed by "# ${page.title}"`)
    if (!page.description || lines[i + 3] !== page.description) problems.push(`${page.url}: the description is missing`)
  }
  for (const [number, line] of prose(lines)) {
    for (const [name, pattern] of leaks) {
      if (pattern.test(line)) problems.push(`line ${number}: ${name}: ${lines[number - 1].trim()}`)
    }
  }
  return problems
}
