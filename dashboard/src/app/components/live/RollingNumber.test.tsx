import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { RollingNumber } from './RollingNumber'

// Text of the markup with every aria-hidden subtree removed, as assistive
// technology would read it. The component's spans do not nest the same tag
// inside themselves other than spans, so a depth count over span tags works.
function readable(html: string) {
  let out = ''
  let hidden = 0
  const stack: boolean[] = []
  for (const part of html.split(/(<[^>]+>)/)) {
    if (part.startsWith('</')) {
      if (stack.pop()) hidden--
    } else if (part.startsWith('<')) {
      const h = part.includes('aria-hidden="true"')
      stack.push(h)
      if (h) hidden++
    } else if (!hidden) out += part
  }
  return out
}

describe('RollingNumber', () => {
  it('gives assistive technology the formatted value once', () => {
    const html = renderToStaticMarkup(<RollingNumber value={1059} />)
    expect(readable(html)).toBe('1,059')
    expect(html).toContain('data-value="1059"')
    expect(html.match(/aria-hidden="true"/g)).toHaveLength(1)
  })

  it('says "Not read yet" once when there is no value', () => {
    expect(readable(renderToStaticMarkup(<RollingNumber value={null} />))).toBe('Not read yet')
  })
})
