import { afterEach, describe, expect, it, vi } from 'vitest'

import { openingWaitMs, watchOpening } from './opening'

type App = Parameters<typeof watchOpening>[0]

type Listener = (p: never) => void

// The fake records the listeners watchOpening registers; ontoolinput and
// ontoolresult deliver a notification to them, as the host would.
const fake = (tool?: string) => {
  const listeners: Record<string, Listener[]> = {}
  return {
    addEventListener: (event: string, handler: Listener) => {
      ;(listeners[event] ??= []).push(handler)
    },
    getHostContext: () => (tool ? { toolInfo: { tool: { name: tool } } } : {}),
    ontoolinput: (p: { arguments?: Record<string, unknown> }) => listeners.toolinput?.forEach((h) => h(p as never)),
    ontoolresult: (p: { isError?: boolean; structuredContent?: unknown }) => listeners.toolresult?.forEach((h) => h(p as never)),
  } as unknown as App & {
    ontoolinput: (p: { arguments?: Record<string, unknown> }) => void
    ontoolresult: (p: { isError?: boolean; structuredContent?: unknown }) => void
  }
}

afterEach(() => {
  vi.useRealTimers()
})

describe('watchOpening', () => {
  it('collects the tool, its arguments and its result', async () => {
    const app = fake('view_repo')
    const opening = watchOpening(app)()
    app.ontoolinput({ arguments: { repo: 'o/r' } })
    app.ontoolresult({ structuredContent: { repo: 'o/r' } })
    expect(await opening).toEqual({ tool: 'view_repo', args: { repo: 'o/r' }, result: { repo: 'o/r' } })
  })

  it('treats an error result as no result and keeps the scope', async () => {
    const app = fake('view_repo')
    const opening = watchOpening(app)()
    app.ontoolinput({ arguments: { repo: 'o/r' } })
    app.ontoolresult({ isError: true, structuredContent: { code: 'E' } })
    expect(await opening).toEqual({ tool: 'view_repo', args: { repo: 'o/r' } })
  })

  it('keeps the tool and the arguments when the result is late', async () => {
    vi.useFakeTimers()
    const app = fake('view_hosts')
    const opening = watchOpening(app)()
    app.ontoolinput({ arguments: { org: 'o' } })
    await vi.advanceTimersByTimeAsync(openingWaitMs)
    expect(await opening).toEqual({ tool: 'view_hosts', args: { org: 'o' } })
  })

  it('keeps a result that arrived before the wait started', async () => {
    const app = fake('view_repo')
    const wait = watchOpening(app)
    app.ontoolresult({ structuredContent: { repo: 'o/r' } })
    expect(await wait()).toEqual({ tool: 'view_repo', args: {}, result: { repo: 'o/r' } })
  })

  it('starts the wait only once connected, so a slow connection keeps the tool', async () => {
    vi.useFakeTimers()
    // The host names no tool until the connection is established.
    let connected = false
    const app = fake()
    app.getHostContext = () => (connected ? ({ toolInfo: { tool: { name: 'view_repo' } } } as ReturnType<App['getHostContext']>) : undefined)
    const wait = watchOpening(app)
    await vi.advanceTimersByTimeAsync(openingWaitMs + 500)
    connected = true
    const opening = wait()
    app.ontoolinput({ arguments: { repo: 'o/r' } })
    app.ontoolresult({ structuredContent: { repo: 'o/r' } })
    expect(await opening).toEqual({ tool: 'view_repo', args: { repo: 'o/r' }, result: { repo: 'o/r' } })
  })
})
