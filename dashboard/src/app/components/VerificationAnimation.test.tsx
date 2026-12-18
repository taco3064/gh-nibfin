import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { caption, description, statusName, STATIC_STEP } from '@/app/lib/verification-animation'

import { VerificationAnimation } from './VerificationAnimation'
import { verificationAnimationText } from './VerificationAnimation.text'

const html = renderToStaticMarkup(<VerificationAnimation />)

describe('VerificationAnimation', () => {
  it('renders the finished board on the server, with no button', () => {
    expect(html).toContain(`data-slot="animation" data-animation="verification" data-state="static" data-step="${STATIC_STEP}"`)
    expect(html).not.toContain('<button')
    expect(html.match(/data-shown="true"/g)).toHaveLength(3)
    expect(html).not.toContain('data-shown="false"')
    for (const s of [caption, statusName, 'Interrupted', 'Skipped', 'Passed', 'commit C']) expect(html).toContain(s)
  })

  it('hides the drawing from screen readers and gives them the text', () => {
    expect(html).toContain('<div aria-hidden="true">')
    expect(html.match(/<ul class="sr-only">.*<\/ul>/)?.[0].match(/<li>/g)).toHaveLength(description.length)
  })

  it('has a text version with the same content', () => {
    const text = verificationAnimationText()
    expect(text).toContain(caption)
    expect(text).toContain('interrupted at once')
    expect(text).toContain(statusName)
  })
})
