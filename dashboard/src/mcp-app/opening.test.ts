import { afterEach, describe, expect, it, vi } from 'vitest'

import { openingWaitMs, watchOpening } from './opening'

type App = Parameters<typeof watchOpening>[0]

const fake = (tool?: string) =>
  ({ getHostContext: () => (tool ? { toolInfo: { tool: { name: tool } } } : {}) }) as unknown as App & {
    ontoolinput: (p: { arguments?: Record<string, unknown> }) => void
    ontoolresult: (p: { isError?: boolean; structuredContent?: unknown }) => void
  }

afterEach(() => {
  vi.useRealTimers()
})

describe('watchOpening', () => {
  it('collects the tool, its arguments and its result', async () => {
    const app = fake('view_repo')
    const opening = watchOpening(app)
    app.ontoolinput({ arguments: { repo: 'o/r' } })
    app.ontoolresult({ structuredContent: { repo: 'o/r' } })
    expect(await opening).toEqual({ tool: 'view_repo', args: { repo: 'o/r' }, result: { repo: 'o/r' } })
  })

  it('treats an error result as no result and keeps the scope', async () => {
    const app = fake('view_repo')
    const opening = watchOpening(app)
    app.ontoolinput({ arguments: { repo: 'o/r' } })
    app.ontoolresult({ isError: true, structuredContent: { code: 'E' } })
    expect(await opening).toEqual({ tool: 'view_repo', args: { repo: 'o/r' } })
  })

  it('keeps the tool and the arguments when the result is late', async () => {
    vi.useFakeTimers()
    const app = fake('view_hosts')
    const opening = watchOpening(app)
    app.ontoolinput({ arguments: { org: 'o' } })
    await vi.advanceTimersByTimeAsync(openingWaitMs)
    expect(await opening).toEqual({ tool: 'view_hosts', args: { org: 'o' } })
  })
})
