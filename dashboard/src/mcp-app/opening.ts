// The tool call that opened the MCP App view, as the host reports it.

import type { App } from '@modelcontextprotocol/ext-apps'

import type { Opening } from './mcp-source'

// How long to wait for the result of the tool call that opened the view
// before reading without it.
export const openingWaitMs = 3000

// watchOpening collects the opening tool's name, arguments and result. It
// must be called before connect, so no notification is missed, and returns
// the wait for the result, to be called once connected: the host names the
// tool only from then on, and a slow connection must not use up the wait.
// When the result does not arrive in time, or is an error, the name and the
// arguments are kept without it, so the card has the right scope and reads
// by itself.
export function watchOpening(app: Pick<App, 'addEventListener' | 'getHostContext'>): () => Promise<Opening | undefined> {
  // Arguments that arrive after the wait ended still reach the later reads.
  const args: Record<string, unknown> = {}
  // Only the first result counts; it may arrive before the wait starts.
  let first: { result: unknown } | undefined
  let arrived = () => {}
  app.addEventListener('toolinput', (p) => {
    Object.assign(args, p.arguments ?? {})
  })
  app.addEventListener('toolresult', (p) => {
    first ??= { result: p.isError ? undefined : p.structuredContent }
    arrived()
  })
  return () =>
    new Promise((resolve) => {
      const settle = () => {
        clearTimeout(timer)
        const tool = app.getHostContext()?.toolInfo?.tool.name
        const result = first?.result
        const read = result && typeof result === 'object' ? { result: result as Record<string, unknown> } : {}
        resolve(tool ? { tool, args, ...read } : undefined)
      }
      const timer = setTimeout(settle, openingWaitMs)
      arrived = settle
      if (first) settle()
    })
}
