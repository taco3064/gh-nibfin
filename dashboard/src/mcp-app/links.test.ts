import { afterEach, describe, expect, it, vi } from 'vitest'

import { externalLink } from './links'

// The unit tests run in Node, which has no Element; a stand-in with the one
// method the code uses.
class FakeElement {
  readonly href: string | null
  constructor(href: string | null) {
    this.href = href
  }

  closest() {
    return this.href === null ? null : { getAttribute: () => this.href }
  }
}

describe('externalLink', () => {
  afterEach(() => vi.unstubAllGlobals())

  it.each([
    ['https://github.com/o/r/issues/1', 'https://github.com/o/r/issues/1'],
    ['http://example.com/a', 'http://example.com/a'],
    ['javascript:alert(1)', undefined],
    ['mailto:a@b.c', undefined],
    ['#section', undefined],
    ['/relative', undefined],
  ])('reads %s as %s', (href, want) => {
    vi.stubGlobal('Element', FakeElement)
    expect(externalLink(new FakeElement(href) as unknown as EventTarget)).toBe(want)
  })

  it('reads nothing from a click that is not on an anchor', () => {
    vi.stubGlobal('Element', FakeElement)
    expect(externalLink(new FakeElement(null) as unknown as EventTarget)).toBeUndefined()
    expect(externalLink(null)).toBeUndefined()
  })
})
