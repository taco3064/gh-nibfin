// Entry of the MCP App View (Proposal R14.16): one self-contained HTML file
// that Claude shows in the chat. It connects to the host with its own small
// module of the MCP Apps protocol (host-app.ts) and reads and writes only
// through the host's tool calls (mcpSource). It makes no network request of
// its own and contains no Sentry: an MCP App runs under a policy that allows
// no outside connection. Nothing is stored; there is no localStorage.

import { createRoot } from 'react-dom/client'

import commandFile from '@/app/data/commands.json'
import { buildCardStrings } from '@/lib/card-strings'
import { cardText, CardTextContext } from '@/lib/card-text'
import { DataSourceContext } from '@/lib/data-source'
import { applyTheme } from '@/lib/theme'
import '@/styles/mcp-app.css'

import { McpApp } from './App'
import { contractVersion } from './contract'
import { createHostApp, type HostContext } from './host-app'
import { mcpSource } from './mcp-source'
import { watchOpening } from './opening'

// applyHost follows the host: its light or dark theme, and its font when it
// gives one (the brand fonts cannot load here).
function applyHost(ctx: HostContext | undefined) {
  if (!ctx) return
  if (ctx.theme === 'light' || ctx.theme === 'dark') applyTheme(ctx.theme)
  const font = ctx.styles?.variables?.['--font-sans']
  if (typeof font === 'string' && font) {
    document.documentElement.style.setProperty('--nf-font-body', font)
    document.documentElement.style.setProperty('--nf-font-heading', font)
  }
}

async function start() {
  const app = createHostApp({ name: 'nibfin-dashboard', version: String(contractVersion) })
  app.addEventListener('hostcontextchanged', () => applyHost(app.getHostContext()))
  const waitForOpening = watchOpening(app)
  await app.connect()
  applyHost(app.getHostContext())
  // A view not opened by a tool has no result to wait for.
  const opening = app.getHostContext()?.toolInfo ? await waitForOpening() : undefined
  // The translation of the card's fixed text comes from the opening tool's
  // `labels` input (Proposal R14.35). It is kept in memory for the life of the
  // page, so it stays through an Issue card, Back and Refresh, and is never
  // sent back. A view without it, or with a bad one, shows English.
  const text = cardText(opening?.args.labels, buildCardStrings(commandFile as { path: string; short: string; long?: string }[]))
  const source = mcpSource(app, { opening: Promise.resolve(opening), text })
  const openLink = app.getHostCapabilities()?.openLinks ? (url: string) => void app.openLink({ url }) : undefined
  createRoot(document.getElementById('root')!).render(
    <CardTextContext value={text}>
      <DataSourceContext value={source}>
        <McpApp read={source.readCard} openLink={openLink} />
      </DataSourceContext>
    </CardTextContext>,
  )
}

void start()
