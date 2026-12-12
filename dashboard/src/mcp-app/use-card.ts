// The card's read: once when the view opens and again on Refresh, always the
// tool that opened the view. A failed read keeps the last data. Nothing is
// stored and no timer reads again.

import { useCallback, useEffect, useRef, useState } from 'react'

import { Sequence } from '@/lib/repo'
import type { ApiError, Outcome } from '@/lib/session'

import type { CardData } from './cards'

export type ReadCard = (signal?: AbortSignal) => Promise<Outcome<CardData>>

export interface Card {
  data?: CardData
  // readAt is the time the request that read data was sent.
  readAt?: number
  reading: boolean
  error?: ApiError
  // answered are the URLs of the Issues whose answer was sent and that have
  // not been read again since: they are not offered for answering again.
  answered: ReadonlySet<string>
  refresh: () => void
  // onAnswered reads again after the answer to an Issue was sent.
  onAnswered: (url: string) => void
  // drop forgets a read in flight, so that it cannot replace the Issue whose
  // answer is being applied and shown.
  drop: () => void
}

const none: ReadonlySet<string> = new Set()

export function useCard(read: ReadCard): Card {
  const [data, setData] = useState<CardData>()
  const [readAt, setReadAt] = useState<number>()
  const [reading, setReading] = useState(true)
  const [error, setError] = useState<ApiError>()
  const [answered, setAnswered] = useState(none)
  const seq = useRef(new Sequence())
  const request = useRef<AbortController | null>(null)

  const send = useCallback(() => {
    const n = seq.current.next()
    request.current?.abort()
    const ctl = new AbortController()
    request.current = ctl
    const sent = Date.now()
    void read(ctl.signal).then((r) => {
      if (!seq.current.current(n)) return
      setReading(false)
      if (!r.ok) {
        setError(r.error)
        return
      }
      setData(r.value)
      setReadAt(sent)
      setError(undefined)
      setAnswered(none)
    })
  }, [read])

  const drop = useCallback(() => {
    seq.current.drop()
    request.current?.abort()
    setReading(false)
  }, [])

  const refresh = useCallback(() => {
    setReading(true)
    send()
  }, [send])

  const onAnswered = useCallback(
    (url: string) => {
      setAnswered((urls) => new Set([...urls, url]))
      refresh()
    },
    [refresh],
  )

  useEffect(() => {
    const s = seq.current
    send()
    return () => {
      s.drop()
      request.current?.abort()
    }
  }, [send])

  return { data, readAt, reading, error, answered, refresh, onAnswered, drop }
}
