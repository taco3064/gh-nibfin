// The limits of the published in-chat view. Claude's connector directory
// refuses a page it cannot read or that seems to take payments, so the build
// of the view (vite.config.ts) fails when the built page breaks one of them,
// whatever dependency or setting brought the change. This file has no imports
// because vite.config.ts loads it.

export const maxPageBytes = 1_500_000
export const maxLineLength = 2500
// The Worker accepts a string table of at most this many characters.
export const maxTableLength = 64 * 1024

export const paymentTexts = [
  'credit card', 'credit_card', 'card number', 'payment', 'iban', 'currency code', 'currency_code',
  'apple-pay', 'apple pay', 'applepay', 'google pay', 'googlepay', 'paypal', 'stripe', 'checkout',
  'cardholder', 'card-number', 'cardnumber', 'cc-number', 'cc-csc', 'cc-exp',
]
// The names of a card's security code are refused only as whole words, so a
// name such as cvClass is allowed.
export const paymentWords = ['cvv', 'cvc']
// The letters of an embedded image can spell these by chance, anywhere in it.
export const imageTexts = ['cvv', 'cvc', 'iban']

// An embedded image; the group is its base64 text.
const embeddedImage = /data:image\/[a-z+.-]+;base64,([A-Za-z0-9+/=]*)/g

const sourceAddress = 'https://github.com/taco3064/gh-nibfin'

// checkPage returns what is wrong with the built page, nothing when it is fine.
export function checkPage(html: string, contractVersion: number): string[] {
  const problems: string[] = []

  const bytes = new TextEncoder().encode(html).length
  if (bytes > maxPageBytes) problems.push(`the page is ${bytes} bytes; the limit is ${maxPageBytes}`)

  // An embedded image is one long run of letters, not code or wording: it is
  // left out here and searched only for the short card words.
  const code = html.replace(embeddedImage, '')
  code.split('\n').forEach((line, i) => {
    if (line.length > maxLineLength) problems.push(`line ${i + 1} is ${line.length} characters long; the limit is ${maxLineLength}`)
  })

  const lower = code.toLowerCase()
  for (const text of paymentTexts) {
    if (lower.includes(text)) problems.push(`the page contains the text "${text}"`)
  }
  for (const word of paymentWords) {
    if (new RegExp(`\\b${word}\\b`).test(lower)) problems.push(`the page contains the word "${word}"`)
  }
  const images = [...html.matchAll(embeddedImage)].map((m) => m[1].toLowerCase())
  for (const text of imageTexts) {
    if (images.some((image) => image.includes(text))) problems.push(`an embedded image contains the text "${text}"`)
  }

  // The bundler writes each module's path in a comment before its code.
  const modules = [...code.matchAll(/^\/\/ (?:\\0)?((?:node_modules|src)\/\S+)$/gm)].map((m) => m[1])
  if (modules.length === 0) problems.push('the script names no module: it is not built as readable code')
  for (const name of modules.filter((m) => /node_modules\/(zod|@modelcontextprotocol)\//.test(m))) {
    problems.push(`the page holds the module ${name}`)
  }

  const comment = /^<!doctype html>\s*<!--([\s\S]*?)-->/i.exec(html)?.[1] ?? ''
  // A whole word must be the address: a longer address, or one that holds it,
  // names another source. The comma that ends the clause is not part of it.
  const namesSource = comment.split(/\s+/).some((word) => word.replace(/,$/, '') === sourceAddress)
  if (!namesSource || !comment.includes('dashboard/src/mcp-app')) {
    problems.push('no comment right after the doctype says where the source of the page is')
  }

  // The Worker reads both elements between the first <head and the first </head>.
  const start = html.indexOf('<head')
  const head = start < 0 ? '' : html.slice(start, html.indexOf('</head>', start) + 1)
  if (!head.includes(`<meta name="nibfin-mcp-app-contract" content="${contractVersion}">`)) {
    problems.push(`the head has no nibfin-mcp-app-contract tag of version ${contractVersion}`)
  }
  const table = /<script type="application\/json" id="nibfin-mcp-app-strings">([\s\S]*?)<\/script>/.exec(head)?.[1]
  if (table === undefined) problems.push('the head has no nibfin-mcp-app-strings table')
  else {
    if (table.length > maxTableLength) problems.push(`the string table is ${table.length} characters; the limit is ${maxTableLength}`)
    try {
      JSON.parse(table)
    } catch {
      problems.push('the string table is not valid JSON')
    }
  }

  return problems
}
