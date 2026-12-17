import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { InChatCards } from './InChatCards'
import { inChatCardsText } from './InChatCards.text'

const image = (name: string) => ({ src: `/${name}.png`, width: 750, height: 900, format: 'png' as const })
const pair = (name: string) => ({ dark: image(`${name}-dark`), light: image(`${name}-light`) })
const html = renderToStaticMarkup(<InChatCards status={pair('status')} issue={pair('issue')} delivered={pair('delivered')} />)

describe('InChatCards', () => {
  it('shows the status, Issue and delivered-trend cards in order', () => {
    expect([...html.matchAll(/data-card="(\w+)"/g)].map((m) => m[1])).toEqual(['status', 'issue', 'delivered'])
    expect([...html.matchAll(/<figcaption[^>]*>(.*?)<\/figcaption>/g)].map((m) => m[1])).toEqual(['Status card', 'Issue card', 'Delivered-trend card'])
  })

  it('has one dark and one light image with alt text per card, at the captured width', () => {
    const images = [...html.matchAll(/<img [^>]*>/g)].map((m) => m[0])
    expect(images).toHaveLength(6)
    for (const img of images) {
      expect(img).toMatch(/alt="[^"]{10,}"/)
      expect(img).toContain('width="375"')
      expect(img).toContain('height="450"')
    }
    expect(images.filter((i) => i.includes('dark:block') && i.includes('-dark.png'))).toHaveLength(3)
    expect(images.filter((i) => i.includes('dark:hidden') && i.includes('-light.png'))).toHaveLength(3)
  })
})

describe('inChatCardsText', () => {
  it('names the three cards once, without images', () => {
    const text = inChatCardsText()
    expect(text).toMatch(/Status card[\s\S]*Issue card[\s\S]*Delivered-trend card/)
    expect(text).not.toContain('![')
  })
})
