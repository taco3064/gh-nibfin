// The head tags the public website adds for search engines and link previews:
// the default share image of every page with its size and alternative text, and
// the Google Search Console verification tag when the build sets a code. A page
// with its own image sets og:image, og:image:width, og:image:height,
// og:image:alt and twitter:image in its frontmatter head, which replaces these;
// a tag it leaves out would keep describing the default image.
export interface SearchHeadInput {
  site: string
  base: string
  googleSiteVerification: string | undefined
}

const imageAlt = 'The Nibfin wordmark above the sentence "Nibfin takes a GitHub Issue from scope to a merged, delivered change with AI agents on your own stations."'

export function searchHead({ site, base, googleSiteVerification }: SearchHeadInput) {
  // public/share-image.png, 1200×630; previews need its absolute URL. The
  // alternative text quotes the sentence drawn in the image.
  const image = new URL('share-image.png', new URL(base, site)).href
  const tags: Record<string, string>[] = [
    // Open Graph reads the three tags after og:image as that image's own.
    { property: 'og:image', content: image },
    { property: 'og:image:width', content: '1200' },
    { property: 'og:image:height', content: '630' },
    { property: 'og:image:alt', content: imageAlt },
    { name: 'twitter:image', content: image },
  ]
  const code = googleSiteVerification?.trim()
  if (code) tags.push({ name: 'google-site-verification', content: code })
  return tags.map((attrs) => ({ tag: 'meta' as const, attrs }))
}
