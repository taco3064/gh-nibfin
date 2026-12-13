import { Diagram } from './diagram'
import { claudeRoutesCaption, claudeRoutes } from '@/app/lib/claude-routes'

/** The ways Claude reaches Nibfin, and what runs only in your own terminal. */
export function ClaudeRoutes() {
  return (
    <Diagram
      name="claude-routes"
      spec={claudeRoutes}
      {...claudeRoutesCaption}
    />
  )
}
