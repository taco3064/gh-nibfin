import { Diagram } from './diagram'
import { claudeRoutes } from '@/app/lib/claude-routes'

/** The ways Claude reaches Nibfin, and what runs only in your own terminal. */
export function ClaudeRoutes() {
  return (
    <Diagram
      name="claude-routes"
      spec={claudeRoutes}
      title="How Claude reaches Nibfin"
      description="The connector and the plugin both reach Nibfin MCP. Only the plugin runs commands on your machine."
    />
  )
}
