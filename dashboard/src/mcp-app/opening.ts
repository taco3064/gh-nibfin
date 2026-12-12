// The tool call that opened the MCP App view, as the host reports it.

import type { App } from '@modelcontextprotocol/ext-apps'

import type { Opening } from './mcp-source'

// How long to wait for the result of the tool call that opened the view
// before reading without it.
export const openingWaitMs = 3000

// watchOpening collects the opening tool's name, arguments and result. It
// must be set up before connect, so no notification is missed. When the
// result does not arrive in time, or is an error, the name and the arguments
// are kept without it, so the card has the right scope and reads by itself.
export function watchOpening(app: Pick<App, 'ontoolinput' | 'ontoolresult' | 'getHostContext'>): Promise<Opening | undefined> {
  return new Promise((resolve) => {
    // Arguments that arrive after the wait ended still reach the later reads.
    const args: Record<string, unknown> = {}
    const settle = (result?: unknown) => {
      clearTimeout(timer)
      const tool = app.getHostContext()?.toolInfo?.tool.name
      const read = result && typeof result === 'object' ? { result: result as Record<string, unknown> } : {}
      resolve(tool ? { tool, args, ...read } : undefined)
    }
    const timer = setTimeout(() => settle(), openingWaitMs)
    app.ontoolinput = (p) => {
      Object.assign(args, p.arguments ?? {})
    }
    app.ontoolresult = (p) => settle(p.isError ? undefined : p.structuredContent)
  })
}
