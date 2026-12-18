import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { caption, description, plan, requests, status, STATIC_STEP } from '@/app/lib/plan-chat-animation'

import { PlanChatAnimation } from './PlanChatAnimation'
import { planChatAnimationText } from './PlanChatAnimation.text'

const html = renderToStaticMarkup(<PlanChatAnimation />)

describe('PlanChatAnimation', () => {
  it('renders the finished chat on the server, with no button', () => {
    expect(html).toContain(`data-slot="animation" data-animation="plan-chat" data-state="static" data-step="${STATIC_STEP}"`)
    expect(html).not.toContain('<button')
    expect(html.match(/data-shown="true"/g)).toHaveLength(4)
    expect(html).not.toContain('data-shown="false"')
    for (const s of [caption, requests.status, requests.task, status.needs.title, `Blocked by #${plan[0].number}`]) expect(html).toContain(s)
    for (const i of plan) expect(html).toContain(`#${i.number}`)
  })

  it('hides the drawing from screen readers and gives them the text', () => {
    expect(html).toContain('<div aria-hidden="true">')
    expect(html.match(/<ul class="sr-only">.*<\/ul>/)?.[0].match(/<li>/g)).toHaveLength(description.length)
  })

  it('has a text version with the same content', () => {
    const text = planChatAnimationText()
    expect(text).toContain(caption)
    expect(text).toContain(requests.task)
    expect(text).toContain('Blocked by')
  })
})
