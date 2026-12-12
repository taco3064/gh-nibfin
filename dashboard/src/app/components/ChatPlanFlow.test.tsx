import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { ChatPlanFlow } from './ChatPlanFlow'

const html = renderToStaticMarkup(<ChatPlanFlow />)
const text = (s: string) => s.replaceAll('<!-- -->', '').replace(/<[^>]+>/g, '')
const items = [...html.match(/<ol class="sr-only">(.*)<\/ol>/)![1].matchAll(/<li>(.*?)<\/li>/g)].map((m) => text(m[1]))

describe('ChatPlanFlow', () => {
  it('is a diagram figure named chat-plan', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
    expect(html).toContain('data-diagram="chat-plan"')
    expect(html).toContain('Plan and publish in a chat')
  })

  it('has a reading list', () => {
    expect(items.length).toBeGreaterThan(0)
    console.log(JSON.stringify(items.map((i) => i.split(':')[0])))
  })
})
