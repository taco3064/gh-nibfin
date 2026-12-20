import { describe, expect, it } from 'vitest'

import { searchHead } from './search-head'

const site = 'https://taco3064.github.io'
const base = '/gh-nibfin/'

const images = (url: string) => [
  { tag: 'meta', attrs: { property: 'og:image', content: url } },
  { tag: 'meta', attrs: { property: 'og:image:width', content: '1200' } },
  { tag: 'meta', attrs: { property: 'og:image:height', content: '630' } },
  { tag: 'meta', attrs: { property: 'og:image:alt', content: expect.stringContaining('Nibfin wordmark') } },
  { tag: 'meta', attrs: { name: 'twitter:image', content: url } },
]

describe('searchHead', () => {
  it.each([undefined, '', '   '])('adds only the share image for the verification code %j', (empty) => {
    expect(searchHead({ site, base, googleSiteVerification: empty })).toEqual(images(`${site}/gh-nibfin/share-image.png`))
  })

  it('adds one verification tag with the trimmed code', () => {
    expect(searchHead({ site, base, googleSiteVerification: ' abc_123 \n' })).toEqual([
      ...images(`${site}/gh-nibfin/share-image.png`),
      { tag: 'meta', attrs: { name: 'google-site-verification', content: 'abc_123' } },
    ])
  })

  it.each([
    ['https://example.com/', '/', 'https://example.com/share-image.png'],
    ['http://localhost:4321', '/a/b/', 'http://localhost:4321/a/b/share-image.png'],
  ])('builds the image URL from the site %s and base %s', (otherSite, otherBase, url) => {
    expect(searchHead({ site: otherSite, base: otherBase, googleSiteVerification: '' })).toEqual(images(url))
  })
})
