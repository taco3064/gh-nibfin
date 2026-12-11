import { useCallback, useLayoutEffect, useRef, useState } from 'react'

import { useDataSource, type PersonSource } from '@/lib/data-source'
import type { Change } from '@/lib/issue'
import type { LiveEvent } from '@/lib/live'
import { withNibfinHost } from '@/lib/nibfin'
import { applyPersonChanges, replaceIssue } from '@/lib/person'
import { complete, dropPartial, fillPersonView, takePartial, type Shown } from '@/lib/partial'
import type { ApiError } from '@/lib/session'
import type { PersonView } from '@/lib/status'

// Live is the live stream: connecting until its first snapshot, on while it
// runs, off with the reason once it ended.
export type Live = { state: 'connecting' } | { state: 'on' } | { state: 'off'; error: ApiError }

// HostFeed is whether the server follows nibfin-host's feed of this host.
export interface HostFeed {
  watching: boolean
  error?: ApiError
}

// PersonStatus is the person source with the state of its live stream. A
// data source without a stream leaves the stream fields unset.
export interface PersonStatus extends PersonSource {
  live?: Live
  hostFeed?: HostFeed
  // checkError is the last failed GitHub check, until a check succeeds.
  checkError?: ApiError
  // liveReadError is the last failed live re-read, until the next one.
  liveReadError?: ApiError
}

const time = (at: string) => {
  const t = Date.parse(at)
  return Number.isNaN(t) ? Date.now() : t
}

// usePersonStatus reads the person view from the data source once start is
// true. A source with a live stream is followed, which keeps the data
// current; when the stream ends before its first snapshot, the status is
// read once instead. A source without one is read once. Until the first read
// is complete, each section shows as it arrives. Nothing reconnects by
// itself; Refresh does.
export function usePersonStatus(start: boolean): PersonStatus {
  const source = useDataSource()
  const [shown, setShown] = useState<Shown<PersonView>>({ loading: complete })
  const setData = useCallback((f: (d: PersonView) => PersonView) => setShown((s) => (s.data ? { ...s, data: f(s.data) } : s)), [])
  const [readAt, setReadAt] = useState<number>()
  const [reading, setReading] = useState(false)
  const [readError, setReadError] = useState<ApiError>()
  const [live, setLive] = useState<Live>({ state: 'connecting' })
  const [hostFeed, setHostFeed] = useState<HostFeed>()
  const [checkError, setCheckError] = useState<ApiError>()
  const [liveReadError, setLiveReadError] = useState<ApiError>()
  const busy = useRef(false)
  const mounted = useRef(true)
  const liveOff = useRef(false)
  const stream = useRef<AbortController | null>(null)

  const read = useCallback(() => {
    if (busy.current) return
    busy.current = true
    setReading(true)
    const sent = Date.now()
    const onPartial = (result: unknown, loading: string[]) => {
      if (mounted.current) setShown((s) => takePartial(s, fillPersonView(result), loading))
    }
    void source.readStatus<PersonView>('', onPartial).then((r) => {
      busy.current = false
      if (!mounted.current) return
      setReading(false)
      if (!r.ok) {
        setReadError(r.error)
        setShown(dropPartial)
      } else if (r.value === undefined || r.value === null) {
        setReadError({ code: 'error', message: 'the status read returned no result' })
        setShown(dropPartial)
      } else {
        setShown({ data: r.value, loading: complete })
        setReadAt(sent)
        setReadError(undefined)
      }
    })
  }, [source])

  const connect = useCallback(() => {
    if (!source.live) {
      read()
      return
    }
    stream.current?.abort()
    const ctl = new AbortController()
    stream.current = ctl
    liveOff.current = false
    let snapshot = false
    setLive({ state: 'connecting' })
    setReading(true)
    const onEvent = (e: LiveEvent) => {
      if (ctl.signal.aborted || !mounted.current) return
      switch (e.event) {
        case 'partial':
          if (!snapshot) setShown((s) => takePartial(s, fillPersonView(e.result), e.loading))
          break
        case 'snapshot':
          if (!snapshot) {
            snapshot = true
            setLive({ state: 'on' })
            setReading(false)
          }
          setShown({ data: e.result, loading: complete })
          setReadAt(time(e.at))
          setReadError(undefined)
          setLiveReadError(undefined)
          break
        case 'issue':
          setData((d) => replaceIssue(d, e.repo, e.issue))
          setLiveReadError(undefined)
          break
        case 'checked':
          setReadAt((t) => Math.max(t ?? 0, time(e.at)))
          setCheckError(undefined)
          break
        case 'nibfinHost': {
          setHostFeed({ watching: e.watching, ...(e.error ? { error: e.error } : {}) })
          const rep = e.nibfinHost
          if (rep) setData((d) => withNibfinHost(d, rep))
          break
        }
        case 'nibfin':
          setData((d) => ({ ...d, nibfin: e.nibfin }))
          break
        case 'error':
          if (e.source === 'github') setCheckError(e.error)
          else setLiveReadError(e.error)
          break
      }
    }
    void source.live(onEvent, ctl.signal).then((end) => {
      if (end.reason === 'aborted' || stream.current !== ctl || !mounted.current) return
      stream.current = null
      liveOff.current = true
      setLive({ state: 'off', error: end.error })
      setLiveReadError(undefined)
      setCheckError(undefined)
      setHostFeed(undefined)
      setReading(false)
      // The page works as without the stream: one read.
      if (!snapshot) read()
    })
  }, [source, read, setData])

  // A layout effect, so that the first frame after start already shows the
  // read in progress. Marking the read as in progress is therefore a state
  // update inside the effect, on purpose.
  useLayoutEffect(() => {
    mounted.current = true
    if (!start) return
    // eslint-disable-next-line react-hooks/set-state-in-effect
    connect()
    return () => {
      mounted.current = false
      stream.current?.abort()
      stream.current = null
    }
  }, [start, connect])

  const refresh = useCallback(() => {
    if (liveOff.current) connect()
    else read()
  }, [connect, read])

  const onChanged = useCallback(
    (changes: Change[]) => {
      if (changes.length === 0) refresh()
      else setData((d) => applyPersonChanges(d, changes))
    },
    [refresh, setData],
  )

  return {
    data: shown.data,
    loading: shown.loading,
    readAt,
    reading,
    readError,
    live: source.live ? live : undefined,
    hostFeed,
    checkError,
    liveReadError,
    refresh,
    onChanged,
  }
}
