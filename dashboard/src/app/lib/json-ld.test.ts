import { describe, expect, it } from 'vitest'

import { jsonLdTag } from './json-ld'

describe('jsonLdTag', () => {
  it('keeps a value from ending the script element', () => {
    const data = { name: '</script><b>' }
    const tag = jsonLdTag(data)
    expect(tag.attrs.type).toBe('application/ld+json')
    expect(tag.content).not.toContain('<')
    expect(JSON.parse(tag.content)).toEqual(data)
  })
})
