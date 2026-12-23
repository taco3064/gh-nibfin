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

  it('names the Plus requests that are not counted, for failures and duplicates', async () => {
    const { practiceResultsText } = await import('./PracticeResults.text')
    const named = 'Requests Nibfin Plus opens for website errors, CodeQL alerts, dependency vulnerabilities, dependency updates, language security updates and language version upgrades are not counted, nor the spec updates of its removed Specification sync.'
    expect(html).toContain(named)
    expect(html).toContain('The same Plus requests are left out.')
    expect(html).not.toContain('Spec-update requests')
    const text = practiceResultsText()
    expect(text).toContain(named)
    expect(text).toContain('The same Plus requests are left out.')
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
