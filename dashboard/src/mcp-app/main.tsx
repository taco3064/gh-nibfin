// Entry of the MCP App View (Proposal R14.16): one self-contained HTML file
// that Claude shows in the chat. It connects to the host with
// @modelcontextprotocol/ext-apps and reads and writes only through the
// host's tool calls (mcpSource). It makes no network request of its own and
// contains no Sentry: an MCP App runs under a policy that allows no outside
// connection. Nothing is stored; there is no localStorage.

import { App } from '@modelcontextprotocol/ext-apps'
import { createRoot } from 'react-dom/client'

import { DataSourceContext } from '@/lib/data-source'
import { applyTheme } from '@/lib/theme'
import '@/styles/mcp-app.css'

import { McpApp } from './App'
import { contractVersion } from './contract'
import { mcpSource, type Opening } from './mcp-source'

type Context = ReturnType<App['getHostContext']>

// applyHost follows the host: its light or dark theme, and its font when it
// gives one (the brand fonts cannot load here).
function applyHost(ctx: Context) {
  if (!ctx) return
  if (ctx.theme === 'light' || ctx.theme === 'dark') applyTheme(ctx.theme)
  const font = ctx.styles?.variables?.['--font-sans']
  if (typeof font === 'string' && font) {
    document.documentElement.style.setProperty('--nf-font-body', font)
    document.documentElement.style.setProperty('--nf-font-heading', font)
  }
}

// How long to wait for the result of the tool call that opened the view
// before reading without it.
const openingWaitMs = 3000

// watchOpening collects the opening tool's arguments and result. It must be
// set up before connect, so no notification is missed.
function watchOpening(app: App): Promise<Opening | undefined> {
  return new Promise((resolve) => {
    let args: Record<string, unknown> = {}
    const timer = setTimeout(() => resolve(undefined), openingWaitMs)
    app.ontoolinput = (p) => {
      args = p.arguments ?? {}
    }
    app.ontoolresult = (p) => {
      clearTimeout(timer)
      const tool = app.getHostContext()?.toolInfo?.tool.name
      const result = p.structuredContent
      resolve(tool ? { tool, args, ...(result && typeof result === 'object' ? { result: result as Record<string, unknown> } : {}) } : undefined)
    }
  })
}

async function start() {
  const app = new App({ name: 'nibfin-dashboard', version: String(contractVersion) }, {})
  app.onhostcontextchanged = () => applyHost(app.getHostContext())
  const watched = watchOpening(app)
  await app.connect()
  applyHost(app.getHostContext())
  // A view not opened by a tool has no result to wait for.
  const opening = app.getHostContext()?.toolInfo ? await watched : undefined
  const source = mcpSource(app, { opening: Promise.resolve(opening) })
  const openLink = app.getHostCapabilities()?.openLinks ? (url: string) => void app.openLink({ url }) : undefined
  createRoot(document.getElementById('root')!).render(
    <DataSourceContext value={source}>
      <McpApp opening={opening} openLink={openLink} />
    </DataSourceContext>,
  )
}

void start()
