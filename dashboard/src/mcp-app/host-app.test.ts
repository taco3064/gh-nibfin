import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { createHostApp, requestTimeoutMs, type HostWindow } from './host-app'
import { watchOpening } from './opening'

type Sent = { id?: number; method?: string; params?: Record<string, unknown>; result?: unknown; error?: unknown; jsonrpc: string }

// host is a fake window whose parent records what the view posts. deliver
// sends the view a message, from the parent unless another source is given.
function host() {
  const sent: Sent[] = []
  const origins: string[] = []
  const listeners = new Set<(e: MessageEvent) => void>()
  const frames: (() => void)[] = []
  let resized = () => {}
  const size = { content: 100.4, width: 375 }
  const style = { height: '' }
  const parent = {
    postMessage: (m: unknown, origin: string) => {
      sent.push(m as Sent)
      origins.push(origin)
    },
  }
  const win: HostWindow = {
    parent,
    addEventListener: (_type, l) => void listeners.add(l),
    removeEventListener: (_type, l) => void listeners.delete(l),
    get innerWidth() {
      return size.width
    },
    document: {
      documentElement: {
        style,
        // Without max-content the root is as high as the frame.
        getBoundingClientRect: () => ({ height: style.height === 'max-content' ? size.content : 900 }),
      },
      body: {},
    },
    requestAnimationFrame: (callback) => frames.push(callback),
    ResizeObserver: class {
      constructor(callback: () => void) {
        resized = callback
      }

      observe() {}
    },
  }
  const deliver = (data: unknown, source: unknown = parent) => listeners.forEach((l) => l({ data, source } as MessageEvent))
  const frame = () => frames.splice(0).forEach((f) => f())
  const last = (method: string) => sent.filter((m) => m.method === method).at(-1)!
  const answer = (method: string, result: unknown) => deliver({ jsonrpc: '2.0', id: last(method).id, result })
  const notify = (method: string, params: unknown) => deliver({ jsonrpc: '2.0', method, params })
  const sizes = () => sent.filter((m) => m.method === 'ui/notifications/size-changed').map((m) => m.params)
  const resize = (content: number) => {
    size.content = content
    resized()
    frame()
  }
  return { win, sent, origins, listeners, style, deliver, frame, last, answer, notify, sizes, resize }
}

const initialized = { protocolVersion: '2026-01-26', hostInfo: { name: 'h', version: '1' }, hostCapabilities: { openLinks: {} }, hostContext: { theme: 'dark', locale: 'en' } }

async function connected() {
  const h = host()
  const app = createHostApp({ name: 'view', version: '2' }, h.win)
  const done = app.connect()
  h.answer('ui/initialize', initialized)
  await done
  return { h, app }
}

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

describe('the handshake', () => {
  it('initializes, keeps what the host says and reports it is ready', async () => {
    const { h, app } = await connected()
    expect(h.sent[0]).toEqual({
      jsonrpc: '2.0',
      id: 1,
      method: 'ui/initialize',
      params: { appInfo: { name: 'view', version: '2' }, appCapabilities: {}, protocolVersion: '2026-01-26' },
    })
    expect(h.sent[1]).toEqual({ jsonrpc: '2.0', method: 'ui/notifications/initialized' })
    expect(h.origins.every((o) => o === '*')).toBe(true)
    expect(app.getHostContext()).toEqual(initialized.hostContext)
    expect(app.getHostCapabilities()).toEqual({ openLinks: {} })
  })

  it('stops listening and rejects when the host refuses it', async () => {
    const h = host()
    const done = createHostApp({ name: 'view', version: '2' }, h.win).connect()
    h.deliver({ jsonrpc: '2.0', id: 1, error: { code: -32603, message: 'no' } })
    await expect(done).rejects.toMatchObject({ message: 'no', code: -32603 })
    expect(h.listeners.size).toBe(0)
  })
})

describe('the opening tool', () => {
  const input = 'ui/notifications/tool-input'
  const result = 'ui/notifications/tool-result'

  it.each(['before', 'after'])('delivers the input and result sent %s connect ends', async (when) => {
    const h = host()
    const app = createHostApp({ name: 'view', version: '2' }, h.win)
    const wait = watchOpening(app)
    const done = app.connect()
    const send = () => {
      h.notify(input, { arguments: { repo: 'o/r' } })
      h.notify(result, { structuredContent: { repo: 'o/r' } })
    }
    if (when === 'before') send()
    h.answer('ui/initialize', { ...initialized, hostContext: { toolInfo: { tool: { name: 'view_repo' } } } })
    await done
    const opening = wait()
    if (when === 'after') send()
    expect(await opening).toEqual({ tool: 'view_repo', args: { repo: 'o/r' }, result: { repo: 'o/r' } })
  })
})

describe('the host context', () => {
  it('merges a change and keeps the earlier fields', async () => {
    const { h, app } = await connected()
    const seen: unknown[] = []
    app.addEventListener('hostcontextchanged', () => seen.push(app.getHostContext()))
    h.notify('ui/notifications/host-context-changed', { theme: 'light' })
    expect(seen).toEqual([{ theme: 'light', locale: 'en' }])
  })
})

describe('a tool call', () => {
  const params = { name: 'view_repo', arguments: { repo: 'o/r' } }

  it('answers the result of the host', async () => {
    const { h, app } = await connected()
    const call = app.callServerTool(params)
    const sent = h.last('tools/call')
    expect(sent.params).toEqual({ ...params, _meta: { progressToken: sent.id } })
    h.answer('tools/call', { content: [], structuredContent: { a: 1 } })
    await expect(call).resolves.toEqual({ content: [], structuredContent: { a: 1 } })
  })

  it('answers an error result as it is', async () => {
    const { h, app } = await connected()
    const call = app.callServerTool(params)
    h.answer('tools/call', { isError: true, content: [{ type: 'text', text: 'bad' }] })
    await expect(call).resolves.toMatchObject({ isError: true })
  })

  it('rejects with the code of a refusal by the host', async () => {
    const { h, app } = await connected()
    const call = app.callServerTool(params)
    h.deliver({ jsonrpc: '2.0', id: h.last('tools/call').id, error: { code: -32602, message: 'not allowed' } })
    await expect(call).rejects.toMatchObject({ message: 'not allowed', code: -32602 })
  })

  it.each([['not an object', 'text'], ['with content that is no list', { content: 'x' }]])('rejects a result %s without a code', async (_name, result) => {
    const { h, app } = await connected()
    const call = app.callServerTool(params).catch((e: unknown) => e)
    h.answer('tools/call', result)
    expect(await call).toBeInstanceOf(Error)
    expect(await call).not.toHaveProperty('code')
  })

  it('gives up after the timeout, without a code, and tells the host', async () => {
    const { h, app } = await connected()
    const call = app.callServerTool(params).catch((e: unknown) => e)
    const { id } = h.last('tools/call')
    await vi.advanceTimersByTimeAsync(requestTimeoutMs)
    expect(await call).toMatchObject({ message: 'Request timed out' })
    expect(await call).not.toHaveProperty('code')
    expect(h.last('notifications/cancelled').params).toMatchObject({ requestId: id })
  })

  it('starts the wait again on progress', async () => {
    const { h, app } = await connected()
    const call = app.callServerTool(params)
    await vi.advanceTimersByTimeAsync(requestTimeoutMs - 1)
    h.notify('notifications/progress', { progressToken: h.last('tools/call').id, progress: 1 })
    await vi.advanceTimersByTimeAsync(requestTimeoutMs - 1)
    h.answer('tools/call', { content: [] })
    await expect(call).resolves.toEqual({ content: [] })
  })
})

describe('a link', () => {
  it('asks the host to open it', async () => {
    const { h, app } = await connected()
    const opened = app.openLink({ url: 'https://github.com/o/r' })
    expect(h.last('ui/open-link').params).toEqual({ url: 'https://github.com/o/r' })
    h.answer('ui/open-link', {})
    await expect(opened).resolves.toBeUndefined()
  })
})

describe('the height', () => {
  it('is reported when the content grows and shrinks, once for each change', async () => {
    const { h } = await connected()
    h.frame()
    h.resize(500)
    h.resize(500)
    h.resize(80)
    expect(h.sizes()).toEqual([
      { width: 375, height: 101 },
      { width: 375, height: 500 },
      { width: 375, height: 80 },
    ])
    expect(h.style.height).toBe('')
  })
})

describe('requests and messages of others', () => {
  it.each(['ping', 'ui/resource-teardown'])('answers %s', async (method) => {
    const { h } = await connected()
    h.deliver({ jsonrpc: '2.0', id: 'x', method, params: {} })
    expect(h.sent.at(-1)).toEqual({ jsonrpc: '2.0', id: 'x', result: {} })
  })

  it('answers an unknown request with method not found', async () => {
    const { h } = await connected()
    h.deliver({ jsonrpc: '2.0', id: 7, method: 'tools/list' })
    expect(h.sent.at(-1)).toEqual({ jsonrpc: '2.0', id: 7, error: { code: -32601, message: 'Method not found' } })
  })

  it('ignores a message that is not from the parent or not JSON-RPC', async () => {
    const { h, app } = await connected()
    const listener = vi.fn()
    app.addEventListener('toolinput', listener)
    const count = h.sent.length
    h.deliver({ jsonrpc: '2.0', method: 'ui/notifications/tool-input', params: {} }, {})
    h.deliver({ jsonrpc: '2.0', id: 1, method: 'ping' }, {})
    h.deliver({ method: 'ping', id: 1 })
    h.deliver('ping')
    h.deliver(null)
    h.notify('ui/notifications/unknown', {})
    expect(listener).not.toHaveBeenCalled()
    expect(h.sent).toHaveLength(count)
  })
})
