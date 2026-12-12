import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/app/lib/live-url', () => ({ liveUrl: 'wss://live.example.test' }))

import { PracticeResults } from './PracticeResults'

const html = renderToStaticMarkup(<PracticeResults />)

describe('PracticeResults', () => {
  it('renders the four main stats and the duplicates apart', () => {
    for (const slot of ['practice-delivered', 'practice-failures', 'practice-break-rate', 'practice-stuck']) {
      expect(html).toContain(`data-slot="${slot}"`)
    }
    const dups = html.indexOf('data-slot="practice-duplicates-row"')
    expect(dups).toBeGreaterThan(html.indexOf('data-slot="practice-stuck"'))
    expect(html).toContain('Not counted as failures')
  })

  it('shows not-read-yet and a dash, never 0, before the first snapshot', () => {
    expect(html).toContain('Not read yet')
    expect(html).toContain('—')
  })

  it('states the start date line', () => {
    expect(html).toContain('data-slot="practice-scope"')
    expect(html).toContain('Since ')
  })
})
