import { Cloud, Laptop, Puzzle, Radio, Server, Terminal } from 'lucide-react'

import type { DiagramSpec } from '@/app/components/diagram'

// How Claude reaches Nibfin: the connector, which installs Nibfin, goes through
// Anthropic's cloud to Nibfin MCP on the Worker; the recommended Claude Code
// plugin reaches the same Nibfin MCP directly; the plugins also run `gh nibfin`
// on your machine; and Nibfin MCP sends station
// commands to the relay on a Linux station. The first `station add`, the
// authorization and provider logins happen only in your own terminal.
const kinds: NonNullable<DiagramSpec['kinds']> = [
  { id: 'cloud', title: 'Anthropic’s cloud', description: 'The connector connects from here.', icon: Cloud, tone: 'info' },
  { id: 'nibfin', title: 'Nibfin', description: 'Nibfin MCP runs on the Nibfin Worker.', icon: Server, tone: 'primary' },
  { id: 'machine', title: 'Your machine', description: 'Your computer and your Linux station.', icon: Laptop, tone: 'warning' },
]

const nodes: DiagramSpec['nodes'] = [
  { id: 'connector', title: 'Claude connector', detail: 'Claude on the web, desktop or mobile', icon: Cloud, kinds: ['cloud'] },
  { id: 'plugin', title: 'Claude Code plugin', detail: 'recommended: skills and your own shell', icon: Puzzle, kinds: ['machine'] },
  { id: 'mcp', title: 'Nibfin MCP', detail: 'acts as you, with your GitHub permissions', icon: Server, kinds: ['nibfin'] },
  { id: 'cli', title: 'gh nibfin on this machine', detail: 'behind Claude Code’s permission prompt', icon: Terminal, kinds: ['machine'] },
  { id: 'relay', title: 'Relay on your Linux station', detail: 'runs one fixed command for each request', icon: Radio, kinds: ['machine'] },
  {
    id: 'terminal',
    title: 'Your own terminal',
    detail: 'the first station add, the gh nibfin authorization and provider logins; never through Nibfin MCP',
    icon: Terminal,
    kinds: ['machine'],
  },
]

export const claudeRoutes: DiagramSpec = {
  nodes,
  edges: [
    { from: 'connector', to: 'mcp' },
    { from: 'plugin', to: 'mcp' },
    { from: 'plugin', to: 'cli' },
    { from: 'mcp', to: 'relay' },
  ],
  kinds,
  kindsTitle: 'Where it runs',
}

// The figure's title and description, shared with the site's text version.
export const claudeRoutesCaption = {
  title: 'How Claude reaches Nibfin',
  description: 'You install Nibfin through the connector. The recommended plugin reaches the same Nibfin MCP, and only the plugins run commands on your machine.',
}
