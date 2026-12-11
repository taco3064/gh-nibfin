import { useEffect, useState } from 'react'

import { useDataSource } from '@/lib/data-source'
import type { Command } from '@/lib/operation'
import type { ApiError } from '@/lib/session'

export type CommandsState = { state: 'loading' } | { state: 'loaded'; commands: Command[] } | { state: 'failed'; error: ApiError }

// useCommands reads the command schema from the data source once enabled;
// until then, and while it is read, the state is loading.
export function useCommands(enabled = true): CommandsState {
  const source = useDataSource()
  const [s, setS] = useState<CommandsState>({ state: 'loading' })
  useEffect(() => {
    if (!enabled) return
    let live = true
    void source.commands().then((r) => {
      if (!live) return
      setS(r.ok ? { state: 'loaded', commands: r.value } : { state: 'failed', error: r.error })
    })
    return () => {
      live = false
    }
  }, [enabled, source])
  return s
}
