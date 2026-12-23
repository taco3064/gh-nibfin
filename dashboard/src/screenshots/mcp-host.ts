// The harness host of the MCP App screenshots: a page that plays Claude's
// side. It embeds the built MCP App file in an iframe under the policy an MCP
// App gets by default (no connection, no outside font, data: images only) and
// answers the view's tool calls through the page's nibfinToolCall function,
// which the screenshot spec provides. It is built only in the screenshots
// mode and never shipped.
//
// Query: tool (the tool that opened the view), args (its arguments, JSON) and
// theme (light or dark). Arguments too long for a URL, such as a translation
// of every string, are set by the page's init script as window.nibfinArgs.

import { AppBridge, PostMessageTransport } from '@modelcontextprotocol/ext-apps/app-bridge'

type ToolCall = (call: { name: string; arguments: Record<string, unknown> }) => Promise<{ isError?: boolean; structuredContent?: unknown }>

declare global {
  interface Window {
    nibfinToolCall: ToolCall
    nibfinOpenedLinks: string[]
    // nibfinHeights are the heights the view asked for, in order.
    nibfinHeights: number[]
    nibfinArgs?: Record<string, unknown>
  }
}

// The default policy of an MCP App View, as a meta tag inside the frame.
const policy =
  "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; media-src data:; connect-src 'none'; font-src 'none'"

async function start() {
  const q = new URLSearchParams(location.search)
  const tool = q.get('tool') ?? 'view_person'
  const args = window.nibfinArgs ?? (JSON.parse(q.get('args') ?? '{}') as Record<string, unknown>)
  const theme = q.get('theme') === 'light' ? 'light' : 'dark'
  window.nibfinOpenedLinks = []
  window.nibfinHeights = []

  const html = await (await fetch('/mcp-app/dashboard.html')).text()
  const frame = document.createElement('iframe')
  frame.setAttribute('sandbox', 'allow-scripts')
  frame.srcdoc = html.replace('<head>', `<head><meta http-equiv="Content-Security-Policy" content="${policy}">`)
  document.body.append(frame)

  const bridge = new AppBridge(
    null,
    { name: 'harness', version: '0' },
    { openLinks: {}, serverTools: {} },
    { hostContext: { theme, toolInfo: { tool: { name: tool, inputSchema: { type: 'object' } } } } },
  )
  bridge.oncalltool = async (params) => {
    const r = await window.nibfinToolCall({ name: params.name, arguments: params.arguments ?? {} })
    return { content: [{ type: 'text', text: JSON.stringify(r.structuredContent ?? {}) }], ...r } as never
  }
  bridge.onopenlink = async (params) => {
    window.nibfinOpenedLinks.push(params.url)
    return {}
  }
  // The view asks for its height (autoResize); the frame follows, so a full
  // page capture shows the whole view.
  bridge.addEventListener('sizechange', ({ height }) => {
    if (!height) return
    window.nibfinHeights.push(height)
    frame.style.height = `${Math.ceil(height)}px`
  })
  bridge.addEventListener('initialized', async () => {
    bridge.sendToolInput({ arguments: args })
    const result = await window.nibfinToolCall({ name: tool, arguments: args })
    await bridge.sendToolResult({ content: [{ type: 'text', text: '' }], ...result } as never)
  })
  await bridge.connect(new PostMessageTransport(frame.contentWindow!, frame.contentWindow!))
}

void start()
