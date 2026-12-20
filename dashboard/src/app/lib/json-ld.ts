// The head tag that carries one JSON-LD object for search engines.
export function jsonLdTag(data: object) {
  // The content is written into the script as is, so "<" is escaped to keep a
  // value from ending the element.
  const content = JSON.stringify(data).replaceAll('<', '\\u003c')
  return { tag: 'script' as const, attrs: { type: 'application/ld+json' }, content }
}
