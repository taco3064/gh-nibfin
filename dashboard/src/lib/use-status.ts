import { useEffect, useState } from 'react'

import { openSession, readProof, type ApiError } from '@/lib/session'
import { usePersonStatus, type Live, type PersonStatus } from '@/lib/use-person-status'

export type { HostFeed, Live } from '@/lib/use-person-status'

export type Connection =
  | { state: 'no-proof' }
  | { state: 'connecting' }
  | { state: 'connected' }
  | { state: 'failed'; error: ApiError }

// Status is the person status of the local Dashboard with the state of its
// session.
export interface Status extends PersonStatus {
  connection: Connection
  live: Live
}

// The proof is read once per page load, before the first render.
const proof = readProof(location.hash, history)

// useStatus opens the session of the local server, then reads the person
// status. Without a proof it sends nothing.
export function useStatus(): Status {
  const [connection, setConnection] = useState<Connection>(proof ? { state: 'connecting' } : { state: 'no-proof' })
  const person = usePersonStatus(connection.state === 'connected')

  useEffect(() => {
    if (!proof) return
    let active = true
    void openSession(proof).then((opened) => {
      if (!active) return
      setConnection(opened.ok ? { state: 'connected' } : { state: 'failed', error: opened.error })
    })
    return () => {
      active = false
    }
  }, [])

  return { ...person, connection, live: person.live ?? { state: 'connecting' } }
}
