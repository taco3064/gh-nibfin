// The head tags the public website adds for search engines and link previews:
// the default share image of every page, and the Google Search Console
// verification tag when the build sets a code. A page with its own image sets
// og:image and twitter:image in its frontmatter head, which replaces these.
export interface SearchHeadInput {
  site: string
  base: string
  googleSiteVerification: string | undefined
}

export function searchHead({ site, base, googleSiteVerification }: SearchHeadInput) {
  // public/share-image.png, 1200×630; previews need its absolute URL.
  const image = new URL('share-image.png', new URL(base, site)).href
  const tags: Record<string, string>[] = [
    { property: 'og:image', content: image },
    { name: 'twitter:image', content: image },
  ]
  const code = googleSiteVerification?.trim()
  if (code) tags.push({ name: 'google-site-verification', content: code })
  return tags.map((attrs) => ({ tag: 'meta' as const, attrs }))
}
