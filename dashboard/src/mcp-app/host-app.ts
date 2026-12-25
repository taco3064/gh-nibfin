// The view's side of the MCP Apps protocol: JSON-RPC 2.0 messages exchanged
// with the host, the parent window, through postMessage. It covers only what
// the in-chat view uses (the handshake, the opening tool's input and result,
// the host context, tool calls, links and the view's height), so the published
// page holds no SDK and stays readable.
// Protocol: https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx

import type { ToolResult } from './mcp-source'

const protocolVersion = '2026-01-26'

// How long a request waits for the host's answer. A progress notification for
// it starts the wait again.
export const requestTimeoutMs = 60_000

const methodNotFound = -32601

export interface HostContext {
  theme?: string
  styles?: { variables?: Record<string, string | undefined> }
  // toolInfo names the tool call that opened the view, if one did.
  toolInfo?: { tool: { name: string } }
  [key: string]: unknown
}

export interface HostCapabilities {
  openLinks?: object
  [key: string]: unknown
}

// HostEvents are the notifications of the host that the view listens to, with
// what a listener receives.
export interface HostEvents {
  hostcontextchanged: HostContext
  toolinput: { arguments?: Record<string, unknown> }
  toolresult: ToolResult
}

const eventMethods: Record<string, keyof HostEvents> = {
  'ui/notifications/host-context-changed': 'hostcontextchanged',
  'ui/notifications/tool-input': 'toolinput',
  'ui/notifications/tool-result': 'toolresult',
}

// HostWindow is the part of the browser's window the module uses.
export interface HostWindow {
  parent: { postMessage(message: unknown, targetOrigin: string): void }
  addEventListener(type: 'message', listener: (event: MessageEvent) => void): void
  removeEventListener(type: 'message', listener: (event: MessageEvent) => void): void
  innerWidth: number
  document: {
    documentElement: { style: { height: string }; getBoundingClientRect(): { height: number } }
    body: object
  }
  requestAnimationFrame(callback: () => void): unknown
  ResizeObserver: new (callback: () => void) => { observe(target: never): void }
}

interface Waiting {
  resolve: (result: Record<string, unknown>) => void
  reject: (error: Error) => void
  restart: () => void
  stop: () => void
}

type Message = Record<string, unknown>

const isObject = (v: unknown): v is Message => typeof v === 'object' && v !== null && !Array.isArray(v)

export function createHostApp(appInfo: { name: string; version: string }, win: HostWindow = window as unknown as HostWindow) {
  const listeners: { [K in keyof HostEvents]: ((params: HostEvents[K]) => void)[] } = {
    hostcontextchanged: [],
    toolinput: [],
    toolresult: [],
  }
  const waiting = new Map<number, Waiting>()
  let lastId = 0
  let context: HostContext | undefined
  let capabilities: HostCapabilities | undefined

  // The host's origin is not known to the page, so messages go to any origin;
  // they are accepted only from the parent window.
  const send = (message: Message) => win.parent.postMessage({ jsonrpc: '2.0', ...message }, '*')
  const notify = (method: string, params?: Message) => send({ method, ...(params ? { params } : {}) })

  // request sends one request and waits for its answer. An error answer of the
  // host rejects with its numeric `code`; a timeout or a result that is not an
  // object rejects without one, because the host may or may not have acted.
  function request(method: string, params: Message, withProgress = false): Promise<Record<string, unknown>> {
    const id = ++lastId
    return new Promise((resolve, reject) => {
      let timer: ReturnType<typeof setTimeout> | undefined
      const stop = () => {
        clearTimeout(timer)
        waiting.delete(id)
      }
      const restart = () => {
        clearTimeout(timer)
        timer = setTimeout(() => {
          stop()
          notify('notifications/cancelled', { requestId: id, reason: 'Request timed out' })
          reject(new Error('Request timed out'))
        }, requestTimeoutMs)
      }
      waiting.set(id, { resolve, reject, restart, stop })
      restart()
      send({ id, method, params: withProgress ? { ...params, _meta: { progressToken: id } } : params })
    })
  }

  function answered(message: Message) {
    const w = typeof message.id === 'number' ? waiting.get(message.id) : undefined
    if (!w) return
    w.stop()
    const error = message.error
    if (isObject(error)) {
      const failure = new Error(typeof error.message === 'string' ? error.message : 'Request failed')
      w.reject(Object.assign(failure, typeof error.code === 'number' ? { code: error.code } : {}))
    } else if (isObject(message.result)) w.resolve(message.result)
    else w.reject(new Error('The host sent a malformed result'))
  }

  function notified(method: string, params: Message) {
    if (method === 'notifications/progress') {
      if (typeof params.progressToken === 'number') waiting.get(params.progressToken)?.restart()
      return
    }
    const event = Object.hasOwn(eventMethods, method) ? eventMethods[method] : undefined
    if (!event) return
    // A change of the context carries only the fields that changed.
    if (event === 'hostcontextchanged') context = { ...context, ...params }
    for (const listener of listeners[event]) listener(params as never)
  }

  function receive(event: MessageEvent) {
    if (event.source !== (win.parent as unknown)) return
    const message = event.data as unknown
    if (!isObject(message) || message.jsonrpc !== '2.0') return
    const { id, method } = message
    if (typeof method !== 'string') {
      if ('result' in message || 'error' in message) answered(message)
      return
    }
    if (id === undefined) {
      notified(method, isObject(message.params) ? message.params : {})
    } else if (method === 'ping' || method === 'ui/resource-teardown') {
      send({ id, result: {} })
    } else {
      send({ id, error: { code: methodNotFound, message: 'Method not found' } })
    }
  }

  // reportSize tells the host the content's size, now and on every change, so
  // the frame follows the card. The root takes the height of its content for
  // the measurement; else the frame's own height would hide that the content
  // became shorter.
  function reportSize() {
    let scheduled = false
    let sent = { width: 0, height: 0 }
    const measure = () => {
      if (scheduled) return
      scheduled = true
      win.requestAnimationFrame(() => {
        scheduled = false
        const root = win.document.documentElement
        const height = root.style.height
        root.style.height = 'max-content'
        const size = { width: Math.ceil(win.innerWidth), height: Math.ceil(root.getBoundingClientRect().height) }
        root.style.height = height
        if (size.width === sent.width && size.height === sent.height) return
        sent = size
        notify('ui/notifications/size-changed', size)
      })
    }
    measure()
    const observer = new win.ResizeObserver(measure)
    observer.observe(win.document.documentElement as never)
    observer.observe(win.document.body as never)
  }

  return {
    // connect listens to the host and makes the handshake. Listeners added
    // before it miss no notification.
    async connect(): Promise<void> {
      win.addEventListener('message', receive)
      try {
        const result = await request('ui/initialize', { appInfo, appCapabilities: {}, protocolVersion })
        capabilities = isObject(result.hostCapabilities) ? result.hostCapabilities : {}
        // A change that arrived during the handshake is newer than the answer.
        context = { ...(isObject(result.hostContext) ? result.hostContext : {}), ...context }
        notify('ui/notifications/initialized')
        reportSize()
      } catch (error) {
        win.removeEventListener('message', receive)
        throw error
      }
    },
    getHostContext: (): HostContext | undefined => context,
    getHostCapabilities: (): HostCapabilities | undefined => capabilities,
    addEventListener<K extends keyof HostEvents>(event: K, listener: (params: HostEvents[K]) => void): void {
      listeners[event].push(listener)
    },
    async callServerTool(params: { name: string; arguments?: Record<string, unknown> }): Promise<ToolResult> {
      const result = await request('tools/call', params, true)
      if (result.content !== undefined && !Array.isArray(result.content)) throw new Error('The host sent a malformed result')
      return result as ToolResult
    },
    async openLink(params: { url: string }): Promise<void> {
      await request('ui/open-link', params)
    },
  }
}

export type HostApp = ReturnType<typeof createHostApp>
