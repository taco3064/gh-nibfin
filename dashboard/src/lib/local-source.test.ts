import { beforeEach, describe, expect, it, vi } from 'vitest'

import { jobLogPath, localSource } from './local-source'
import { openSession, resetSession } from './session'

const id = '0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11'

describe('jobLogPath', () => {
  it('reads the Runner view job through the job route', () => {
    expect(jobLogPath(id)).toBe(`/api/job-log?id=${id}`)
  })

  it('reads an Issue run record through the Issue route with the repo, number and id encoded', () => {
    expect(jobLogPath(id, { repo: 'github.com/o/r', number: 7 })).toBe(`/api/issue-run-log?repo=github.com%2Fo%2Fr&number=7&id=${id}`)
  })
})

describe('localSource', () => {
  const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const path = String(input)
    if (path === '/api/session') return Response.json({ session: 'S' })
    if (path === '/api/commands') return Response.json({ commands: [] })
    if (init?.method === 'DELETE' || path.endsWith('/code')) return new Response(null, { status: 204 })
    if (path === '/api/commands/pause/plan') return Response.json({ id: 'p1' })
    return new Response('{"event":"result","result":{}}\n')
  })
  const source = localSource(fetcher as typeof fetch)
  const session = { 'X-Nibfin-Session': 'S' }
  const json = { ...session, 'Content-Type': 'application/json' }
  const sent = () =>
    fetcher.mock.calls.map(([path, init]) => ({
      path,
      method: init?.method ?? 'GET',
      headers: init?.headers,
      body: init?.body,
    }))

  beforeEach(async () => {
    resetSession()
    await openSession('P', fetcher as typeof fetch)
    fetcher.mockClear()
  })

  it('reads the commands, the status, the live stream and a job log', async () => {
    const signal = new AbortController().signal
    await source.commands()
    await source.readStatus('', () => {})
    await source.readStatus('github.com/o/r', () => {}, signal)
    await source.live!(() => {}, signal)
    await source.jobLog!(id)
    await source.jobLog!(id, { repo: 'github.com/o/r', number: 7 })
    expect(sent()).toEqual([
      { path: '/api/commands', method: 'GET', headers: session },
      { path: '/api/commands/status/read', method: 'POST', headers: json, body: '{}' },
      { path: '/api/commands/status/read', method: 'POST', headers: json, body: '{"repo":"github.com/o/r"}' },
      { path: '/api/live', method: 'GET', headers: session },
      { path: jobLogPath(id), method: 'GET', headers: session },
      { path: jobLogPath(id, { repo: 'github.com/o/r', number: 7 }), method: 'GET', headers: session },
    ])
  })

  it('sends the dialog’s plan, apply, code and drop', async () => {
    await source.plan('station add', { name: 'a' }, () => {})
    await source.apply('p1', true, () => {})
    expect(await source.sendCode('p1', 'abc')).toEqual({ ok: true })
    await source.dropPlan('p1')
    expect(sent()).toEqual([
      { path: '/api/commands/station%20add/plan/stream', method: 'POST', headers: json, body: '{"name":"a"}' },
      { path: '/api/plans/p1/apply', method: 'POST', headers: json, body: '{"confirm":true}' },
      { path: '/api/plans/p1/code', method: 'POST', headers: json, body: '{"code":"abc"}' },
      { path: '/api/plans/p1', method: 'DELETE', headers: session },
    ])
  })

  it('pauses with a plan and an apply without confirmation', async () => {
    expect(await source.changeIssues('pause', ['u'])).toEqual({ state: 'done', changes: [] })
    expect(sent()).toEqual([
      { path: '/api/commands/pause/plan', method: 'POST', headers: json, body: '{"issues":["u"]}' },
      { path: '/api/plans/p1/apply', method: 'POST', headers: json, body: '{"confirm":false}' },
    ])
  })
})
