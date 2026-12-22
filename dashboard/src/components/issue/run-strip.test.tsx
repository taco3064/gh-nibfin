import { describe, expect, it } from 'vitest'

import { cardText, CardTextContext } from '@/lib/card-text'
import type { Run } from '@/lib/status'
import { mount } from '@/lib/testing'

import { RunBars } from './run-strip'

const run = (over: Partial<Run>): Run => ({ repo: 'o/r', name: 'deliver', workflow: 'Nibfin', status: 'completed', conclusion: 'failure', createdAt: '', url: '', ...over })

const names = (m: Awaited<ReturnType<typeof mount>>) => m.all((tag) => tag === 'span').map((p) => String(p['aria-label'] ?? '')).join('|')

describe('the run bars', () => {
  it('name each bar with the translated state word and keep a code that has none', async () => {
    const runs = [run({}), run({ conclusion: null, status: 'running' }), run({ conclusion: 'weird_code' })]
    const text = cardText({ 'run.state.failure': 'fehlgeschlagen', 'run.state.running': 'läuft' })
    const m = await mount(
      <CardTextContext.Provider value={text}>
        <RunBars number={1} runs={runs} />
      </CardTextContext.Provider>,
    )
    const html = names(m)
    expect(html).toContain('deliver, fehlgeschlagen')
    expect(html).toContain('deliver, läuft')
    expect(html).toContain('deliver, weird code')
    expect(html).not.toContain('failure')
    await m.unmount()
  })

  it('read as English without a provider', async () => {
    const m = await mount(<RunBars number={1} runs={[run({})]} />)
    expect(names(m)).toContain('deliver, failure')
    await m.unmount()
  })
})
