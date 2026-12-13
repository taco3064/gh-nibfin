// The text of a page's Starlight hero, which its frontmatter holds and its
// rendered content does not.

import { link, list, paragraph, serialize, strong } from './md'

export interface Hero {
  title?: string
  tagline?: string
  actions?: { text: string; link: string }[]
}

export function heroMarkdown({ title, tagline, actions = [] }: Hero, pageTitle: string, pageUrl: string): string {
  return serialize([
    paragraph(strong(title ?? pageTitle)),
    ...(tagline ? [paragraph(tagline)] : []),
    ...(actions.length ? [list(actions.map((a) => link(a.text, new URL(a.link, pageUrl).href)))] : []),
  ])
}
