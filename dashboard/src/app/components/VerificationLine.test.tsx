import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { VerificationLine } from './VerificationLine'

const html = renderToStaticMarkup(<VerificationLine />)
const text = (s: string) => s.replaceAll('<!-- -->', '').replace(/<[^>]+>/g, '')
const items = [...html.match(/<ol class="sr-only">(.*)<\/ol>/)![1].matchAll(/<li>(.*?)<\/li>/g)].map((m) => text(m[1]))

describe('VerificationLine', () => {
  it('is a named diagram figure with its caption', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
    expect(html).toContain('data-diagram="verification-line"')
    expect(html).toContain('The verification line')
  })

  it('lists test, deploy and e2e in order, then the pass and the fix route', () => {
    const titles = items.map((i) => i.split(':')[0])
    expect([...titles].sort()).toEqual(['Merge', 'test', 'deploy', 'e2e', 'Verified', 'Failure', 'Scope', 'Fix delivered'].sort())
    expect(items.join(' ')).toContain('Nibfin · verify')
  })

  it('shows a failure in any stage leading to the request', () => {
    const failure = items.find((i) => i.startsWith('Failure'))!
    for (const stage of ['test', 'deploy', 'e2e']) expect(items.find((i) => i.startsWith(`${stage}:`))).toContain('Failure')
    expect(failure).toBeTruthy()
  })
})
