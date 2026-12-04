import { describe, expect, it, vi } from 'vitest'

import { ownerReader, parseLive, workerURLPattern } from './owner'

const url = 'https://nibfin-1001.acme-dev.workers.dev'

describe('ownerReader', () => {
  it('reads GET /live without a credential and without following a redirect', async () => {
    const f = vi.fn(async () => Response.json({ build: 'abc', hosts: { online: 1, total: 2 }, slots: { claude: { total: 2, busy: 1 } }, queued: 3, running: 1 }))
    const a = await ownerReader(url, f)()
    expect(a).toEqual({ ok: true, runners: { online: 1, total: 2, slots: [{ provider: 'claude', total: 2, busy: 1 }], queued: 3, running: 1 } })
    const [target, init] = f.mock.calls[0] as unknown as [string, RequestInit]
    expect(target).toBe(`${url}/live`)
    expect(init.redirect).toBe('manual')
    expect(JSON.stringify(init.headers)).not.toMatch(/authorization/i)
  })

  it('makes no request without a valid Worker URL', async () => {
    const f = vi.fn()
    for (const bad of [undefined, '', 'https://evil.example', 'http://nibfin-1.a.workers.dev', `${url}/x`, 'https://nibfin-0.a.workers.dev']) {
      const a = await ownerReader(bad, f)()
      expect(a).toMatchObject({ ok: false, error: { code: 'config_missing' } })
    }
    expect(f).not.toHaveBeenCalled()
    expect(workerURLPattern.test(url)).toBe(true)
  })

  it('reports a redirect, an error status, a non-JSON answer and no answer', async () => {
    const answers: [() => Promise<Response>, string][] = [
      [async () => new Response(null, { status: 302, headers: { Location: 'https://evil.example' } }), 'redirect'],
      [async () => new Response('down', { status: 503 }), 'HTTP 503'],
      [async () => new Response('not json', { status: 200 }), 'not JSON'],
      [async () => Promise.reject(new Error('offline')), 'no answer: offline'],
    ]
    for (const [f, text] of answers) {
      const a = await ownerReader(url, f)()
      expect(a.ok).toBe(false)
      if (!a.ok) {
        expect(a.error.code).toBe('worker_error')
        expect(a.error.message).toContain(text)
      }
    }
  })
})

describe('parseLive', () => {
  it('keeps the counts only, clamped and sorted', () => {
    expect(parseLive({ hosts: { online: 9, total: 2, names: ['box'] }, slots: { codex: { total: 1, busy: 3 }, claude: { total: 2, busy: 0 }, 'Bad Name': { total: 1 } }, queued: -1, running: 1.5, host: 'box' })).toEqual({
      online: 2,
      total: 2,
      slots: [
        { provider: 'claude', total: 2, busy: 0 },
        { provider: 'codex', total: 1, busy: 1 },
      ],
      queued: 0,
      running: 0,
    })
    expect(parseLive(null)).toEqual({ online: 0, total: 0, slots: [], queued: 0, running: 0 })
    expect(parseLive({ slots: [] })).toMatchObject({ slots: [] })
  })

  it('keeps the known fields of each valid job, in order', () => {
    const job = { provider: 'claude', repo: 'acme/core', issue: 7, title: 'Fix <b>it</b>', stage: 'deliver' }
    const untitled = { provider: 'codex', repo: 'a-b/.github', issue: 1, stage: 'new-stage' }
    const bad = [
      null,
      'job',
      { ...job, provider: 'Bad Name' },
      { ...job, repo: 'core' },
      { ...job, repo: 'acme/..' },
      { ...job, repo: '-acme/core' },
      { ...job, repo: 'acme/core/x' },
      { ...job, repo: `acme/${'a'.repeat(101)}` },
      { ...job, repo: 5 },
      { ...job, issue: 0 },
      { ...job, issue: 1.5 },
      { ...job, issue: '7' },
      { ...job, stage: 'Deliver now' },
      { ...job, stage: undefined },
    ]
    const jobs = [{ ...job, host: 'box', runner: 'r1', id: 'job-1' }, ...bad, { ...untitled, title: '  ' }, { ...untitled, title: 5 }]
    expect(parseLive({ jobs }).jobs).toStrictEqual([job, untitled, untitled])
  })

  it('leaves jobs out without a jobs list', () => {
    expect(parseLive({})).not.toHaveProperty('jobs')
    expect(parseLive({ jobs: { provider: 'claude' } })).not.toHaveProperty('jobs')
    expect(parseLive({ jobs: [] }).jobs).toEqual([])
  })
})
