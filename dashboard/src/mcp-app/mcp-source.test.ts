import { describe, expect, it } from 'vitest'

import type { Command, PlanBody } from '@/lib/operation'
import type { ApiError, StreamLine } from '@/lib/session'
import type { PersonView, RepoView } from '@/lib/status'

import commandFile from '@/app/data/commands.json'
import { commandTable, issueRef, mcpSource, ownerRepo, runnableCommands, type ToolApp, type ToolResult } from './mcp-source'

type Args = Record<string, unknown>
type Handler = (args: Args) => ToolResult | Promise<ToolResult>

const ok = (data: object): ToolResult => ({ structuredContent: data, content: [{ type: 'text', text: JSON.stringify(data) }] })
const bad = (code: string, message: string): ToolResult => ({ isError: true, structuredContent: { code, message } })

function fakeApp(handlers: Record<string, Handler | Handler[]>) {
  const calls: { name: string; args: Args }[] = []
  const app: ToolApp = {
    async callServerTool({ name, arguments: args = {} }) {
      calls.push({ name, args })
      const h = handlers[name]
      if (!h) throw new Error(`unexpected tool ${name}`)
      return Array.isArray(h) ? h.shift()!(args) : h(args)
    },
  }
  return { app, calls, names: () => calls.map((c) => c.name) }
}

const noop = () => {}
const issue = { number: 7, title: 't', url: 'https://github.com/o/r/issues/7', labels: ['scope'], pause: false, pending: false, createdAt: 'x' }

describe('commands', () => {
  it('lists only the commands the tools run, with only the flags and arguments they take', async () => {
    const r = await mcpSource(fakeApp({}).app).commands()
    if (!r.ok) throw new Error('commands failed')
    expect(r.value.map((c) => c.api).sort()).toEqual(['init', 'pause', 'resume', 'setup', 'station-code', 'station-revoke'])
    const init = r.value.find((c) => c.api === 'init')!
    expect(init.flags?.map((f) => f.name)).toEqual(['repo'])
    const revoke = r.value.find((c) => c.api === 'station-revoke')!
    expect(revoke.args?.map((a) => a.name)).toEqual(['station'])
    expect(revoke.flags?.map((f) => f.name)).toEqual(['org'])
  })

  it('names only flags and arguments that the CLI definition has', () => {
    const file = commandFile as unknown as Command[]
    for (const [api, t] of Object.entries(commandTable)) {
      const c = file.find((x) => x.api === api)
      expect(c, api).toBeDefined()
      for (const f of t.flags) expect(c!.flags?.map((x) => x.name), `${api} --${f}`).toContain(f)
      for (const a of t.args) expect(c!.args?.map((x) => x.name), `${api} <${a}>`).toContain(a)
    }
    expect(runnableCommands([]).length).toBe(0)
  })
})

describe('parsing', () => {
  it('reads repositories and Issue URLs', () => {
    expect(ownerRepo('github.com/o/r')).toBe('o/r')
    expect(ownerRepo('https://github.com/o/r')).toBe('o/r')
    expect(ownerRepo('o/r')).toBe('o/r')
    expect(ownerRepo('nope')).toBeUndefined()
    expect(issueRef('https://github.com/o/r/issues/7')).toEqual({ repo: 'o/r', issue: 7 })
    expect(issueRef('https://github.com/o/r/pull/7')).toBeUndefined()
  })
})

describe('readStatus', () => {
  const person = ok({
    user: 'me',
    repos: [{ repo: 'o/r', permission: 'WRITE', issues: [issue] }],
    liveJobs: [
      { repo: 'o/r', issue: 7, stage: 'deliver', state: 'running', host: 'h1' },
      { repo: 'o/r', issue: 7, stage: 'shape', state: 'queued', waiting: 'NO_HOST' },
    ],
    truncated: false,
  })

  it('maps the person view, attaches live jobs, and keeps the repository list as not read', async () => {
    const { app } = fakeApp({ view_person: () => person, whoami: () => ok({ login: 'me', installations: [] }) })
    const partials: [unknown, string[]][] = []
    const r = await mcpSource(app, {}).readStatus<PersonView>('', (p, l) => partials.push([p, l]))
    if (!r.ok) throw new Error('read failed')
    const v = r.value
    expect(v.user).toBe('me')
    expect(v.githubHost).toBe('github.com')
    expect(v.nibfinRepos).toBeNull()
    expect(v.nibfinReposError?.code).toBe('REPOS_NOT_READ')
    const jobs = v.repos![0].issues![0].jobs!
    expect(jobs.map((j) => [j.state, j.stage, j.code])).toEqual([
      ['running', 'deliver', undefined],
      ['held', 'shape', 'NO_HOST'],
    ])
    // A queue job has no start time and no "this host"; its station is kept.
    expect(jobs.map((j) => [j.startedAt, j.host])).toEqual([[undefined, 'h1'], [undefined, undefined]])
    // The person view shows before the station reads end.
    expect(partials[0][1]).toEqual(['nibfin'])
  })

  it('reads the Station view: each installation once, at most five, a failed one as an error', async () => {
    const installations = Array.from({ length: 7 }, (_, i) => ({ id: i + 1, account: { login: `org${i + 1}`, type: 'Organization' } }))
    const { app, calls } = fakeApp({
      view_person: () => person,
      whoami: () => ok({ login: 'me', installations }),
      view_hosts: (a) => (a.org === 'org2' ? bad('GITHUB_UNAVAILABLE', 'down') : ok({ url: 'u', installation: 1, owner: a.org, queue: { queued: 0, running: 0, hostsOnline: 1, hostsTotal: 1 }, repos: null })),
    })
    const partials: string[][] = []
    const r = await mcpSource(app, {}).readStatus<PersonView>('', (_, l) => partials.push(l))
    if (!r.ok) throw new Error('read failed')
    expect(calls.filter((c) => c.name === 'view_hosts').map((c) => c.args.org)).toEqual(['org1', 'org2', 'org3', 'org4', 'org5'])
    const workers = r.value.nibfin!.workers!
    expect(workers).toHaveLength(7)
    expect(workers[1].statusError?.code).toBe('GITHUB_UNAVAILABLE')
    expect(workers[5].statusError?.code).toBe('NOT_READ')
    expect(partials.at(-1)).toEqual([])
  })

  it('uses the opening tool result instead of calling the tool again', async () => {
    const { app, names } = fakeApp({ whoami: () => ok({ installations: [] }) })
    const opening = Promise.resolve({ tool: 'view_person', args: {}, result: (person.structuredContent as object) as Record<string, unknown> })
    const r = await mcpSource(app, { opening }).readStatus<PersonView>('', noop)
    expect(r.ok).toBe(true)
    expect(names()).toEqual(['whoami'])
  })

  it('uses an opening view_hosts without org by its owner', async () => {
    const { app, calls } = fakeApp({
      view_person: () => person,
      whoami: () => ok({ login: 'me', installations: [{ id: 7, account: { login: 'Octo-Dev', type: 'Organization' } }] }),
    })
    const result = { url: 'u', installation: 7, owner: 'octo-dev', queue: { queued: 0, running: 0, hostsOnline: 1, hostsTotal: 1 }, repos: null }
    const opening = Promise.resolve({ tool: 'view_hosts', args: {}, result })
    const r = await mcpSource(app, { opening }).readStatus<PersonView>('', noop)
    expect(r.ok).toBe(true)
    expect(calls.filter((c) => c.name === 'view_hosts')).toHaveLength(0)
  })

  it('maps the repository view and accepts github.com/OWNER/REPO', async () => {
    const { app, calls } = fakeApp({
      view_repo: () =>
        ok({
          repo: 'o/r',
          issues: [issue],
          permission: 'ADMIN',
          liveJobs: [],
          lastJob: { repo: 'o/r', stage: 'deliver', host: 'h', startedAt: 'a', endedAt: 'b', result: 'success' },
          health: { runs: 'success', worker: { answered: false, error: { code: 'E', message: 'm' } } },
        }),
    })
    const r = await mcpSource(app, {}).readStatus<RepoView>('github.com/o/r', noop)
    if (!r.ok) throw new Error('read failed')
    expect(calls[0].args).toEqual({ repo: 'o/r' })
    expect(r.value.repo).toBe('github.com/o/r')
    expect(r.value.permission).toBe('ADMIN')
    expect(r.value.lastJob?.result).toBe('success')
    expect(r.value.registered).toBeUndefined()
    expect(r.value.nibfin?.buildError?.code).toBe('E')
  })

  it('maps an error result and a rejected call to an error', async () => {
    const a = fakeApp({ view_repo: () => bad('NOT_INSTALLED', 'no app') })
    const r = await mcpSource(a.app).readStatus('o/r', noop)
    expect(r).toMatchObject({ ok: false, error: { code: 'NOT_INSTALLED', message: 'no app' } })
    const rejected = mcpSource({ callServerTool: () => Promise.reject(Object.assign(new Error('bad args'), { code: -32602 })) }).readStatus('o/r', noop)
    expect(await rejected).toMatchObject({ ok: false, error: { code: '-32602', message: 'bad args' } })
    expect(await mcpSource(fakeApp({}).app).readStatus('nope', noop)).toMatchObject({ ok: false, error: { code: 'invalid_argument' } })
  })
})

const step = (id: string, extra: object = {}) => ({ id, action: 'create', target: id, current: 'absent', next: 'present', noChange: false, ...extra })
const hash = 'a'.repeat(64)

describe('init', () => {
  it('continues a partial plan, reports each round and confirms with the hash', async () => {
    const { app, calls } = fakeApp({
      init: [
        () => ok({ state: 'partial', discovery: 'd1', steps: [step('label:scope')] }),
        () => ok({ state: 'planned', hash, stations: 0, steps: [step('label:scope'), step('ci', { noChange: true })], notes: ['n'] }),
        () => ok({ apply: { state: 'applied', steps: [{ id: 'label:scope', done: true }] }, readback: { state: 'ok', steps: [{ id: 'label:scope', confirmed: true }, { id: 'ci', confirmed: false }] } }),
      ],
    })
    const s = mcpSource(app)
    const events: StreamLine[] = []
    const p = await s.plan<PlanBody>('init', { repo: 'github.com/o/r' }, (l) => events.push(l))
    if (!p.ok) throw new Error('plan failed')
    expect(calls.map((c) => c.args)).toEqual([{ repo: 'o/r' }, { repo: 'o/r', discovery: 'd1' }])
    expect(events.map((e) => e.event)).toEqual(['checking', 'checked', 'checking', 'checked'])
    expect(p.value.plan.notes).toHaveLength(2)
    expect(p.value.plan.confirm).toBe(true)
    expect(p.value.plan.steps!.every((x) => x.afterStart === false)).toBe(true)

    const progress: StreamLine[] = []
    const a = await s.apply<{ items: { id: string; confirmed: boolean }[] }>(p.value.id!, true, (l) => progress.push(l))
    if (!a.ok) throw new Error('apply failed')
    expect(calls[2].args).toEqual({ repo: 'o/r', hash })
    expect(progress[0]).toMatchObject({ event: 'progress', progress: { id: 'label:scope', phase: 'done' } })
    expect(a.value.items.map((i) => [i.id, i.confirmed])).toEqual([['label:scope', true], ['ci', false]])
  })

  it('fails a plan that stays partial after four calls', async () => {
    const { app, calls } = fakeApp({ init: () => ok({ state: 'partial', discovery: 'd', steps: [] }) })
    const p = await mcpSource(app).plan('init', { repo: 'o/r' }, noop)
    expect(p).toMatchObject({ ok: false, error: { code: 'PLAN_INCOMPLETE' } })
    expect(calls).toHaveLength(4)
  })

  it('continues an apply that is partial, with the same hash, up to four calls', async () => {
    const partial = () => ok({ apply: { state: 'partial', discovery: 'x', steps: [] } })
    const { app, calls } = fakeApp({ init: [() => ok({ hash, steps: [step('a')] }), partial, partial, partial, partial] })
    const s = mcpSource(app)
    const p = await s.plan<PlanBody>('init', { repo: 'o/r' }, noop)
    const a = await s.apply(p.ok ? p.value.id! : '', true, noop)
    expect(a).toMatchObject({ ok: false, error: { code: 'APPLY_INCOMPLETE' } })
    expect(calls.slice(1).map((c) => c.args.hash)).toEqual([hash, hash, hash, hash])
  })

  it('ends as a failure when the plan changed', async () => {
    const { app } = fakeApp({ init: [() => ok({ hash, steps: [step('a')] }), () => ok({ hash: 'b'.repeat(64), steps: [step('b')] })] })
    const s = mcpSource(app)
    const p = await s.plan<PlanBody>('init', { repo: 'o/r' }, noop)
    const a = await s.apply(p.ok ? p.value.id! : '', true, noop)
    expect(a).toMatchObject({
      ok: false,
      error: { code: 'PLAN_CHANGED' },
      result: { hash: 'b'.repeat(64), items: [{ id: 'b', confirmed: false }], plan: { operation: 'init', steps: [{ id: 'b' }] } },
    })
  })

  it('maps a lost apply answer to unknown', async () => {
    let n = 0
    const app: ToolApp = {
      callServerTool: () => (n++ === 0 ? Promise.resolve(ok({ hash, steps: [step('a')] })) : Promise.reject(new Error('closed'))),
    }
    const s = mcpSource(app)
    const p = await s.plan<PlanBody>('init', { repo: 'o/r' }, noop)
    expect(await s.apply(p.ok ? p.value.id! : '', true, noop)).toMatchObject({ ok: false, unknown: true })
  })
})

describe('cancelling a preview', () => {
  it('makes no call when already aborted and stores nothing', async () => {
    const { app, calls } = fakeApp({ init: () => ok({ hash, steps: [] }) })
    const ac = new AbortController()
    ac.abort()
    const p = await mcpSource(app).plan('init', { repo: 'o/r' }, noop, ac.signal)
    expect(p).toMatchObject({ ok: false, error: { code: 'ABORTED' } })
    expect(calls).toHaveLength(0)
  })

  it('makes no further init call after an abort between continuation calls', async () => {
    const ac = new AbortController()
    const { app, calls } = fakeApp({
      init: () => {
        ac.abort()
        return ok({ state: 'partial', discovery: 'd', steps: [] })
      },
    })
    const p = await mcpSource(app).plan('init', { repo: 'o/r' }, noop, ac.signal)
    expect(p).toMatchObject({ ok: false, error: { code: 'ABORTED' } })
    expect(calls).toHaveLength(1)
  })

  it('ignores the answer of a call in flight and keeps no plan', async () => {
    let release: (r: ToolResult) => void = noop
    const app: ToolApp = { callServerTool: () => new Promise((r) => (release = r)) }
    const s = mcpSource(app)
    const ac = new AbortController()
    const pending = s.plan<PlanBody>('station-code', { org: 'o' }, noop, ac.signal)
    ac.abort()
    expect(await pending).toMatchObject({ ok: false, error: { code: 'ABORTED' } })
    release(ok({ installation: { id: 1, account: 'o' }, preview: 'p' }))
    // The late answer left no plan: nothing can be applied.
    expect(await s.apply('mcp-plan-1', true, noop)).toMatchObject({ ok: false, error: { code: 'PLAN_GONE' } })
  })

  it('makes no further continuation call once an init apply is aborted', async () => {
    const ac = new AbortController()
    const { app, calls } = fakeApp({
      init: [
        () => ok({ hash, steps: [step('a')] }),
        () => {
          ac.abort()
          return ok({ apply: { state: 'partial', discovery: 'x', steps: [{ id: 'a', done: true }] } })
        },
      ],
    })
    const s = mcpSource(app)
    const p = await s.plan<PlanBody>('init', { repo: 'o/r' }, noop)
    const a = await s.apply(p.ok ? p.value.id! : '', true, noop, ac.signal)
    expect(a.ok).toBe(false)
    expect(calls).toHaveLength(2)
  })

  it('drops a stored plan on dropPlan', async () => {
    const { app } = fakeApp({ init: () => ok({ hash, steps: [] }) })
    const s = mcpSource(app)
    const p = await s.plan<PlanBody>('init', { repo: 'o/r' }, noop)
    const id = p.ok ? p.value.id! : ''
    await s.dropPlan(id)
    expect(await s.apply(id, true, noop)).toMatchObject({ ok: false, error: { code: 'PLAN_GONE' } })
  })
})

describe('setup, station code and station revoke', () => {
  it('plans setup read-only with the install link', async () => {
    const { app } = fakeApp({ setup: () => ok({ install_url: 'https://github.com/apps/x/installations/new', installed: false }) })
    const p = await mcpSource(app).plan<PlanBody>('setup', { org: 'o' }, noop)
    if (!p.ok) throw new Error('plan failed')
    expect(p.value.id).toBeUndefined()
    expect(p.value.plan.readOnly).toBe(true)
    expect(p.value.plan.notes?.[0]).toContain('https://github.com/apps/x/installations/new')
    expect(p.value.result?.items?.[0].confirmed).toBe(false)
  })

  it('previews station code without yes, then applies with yes and shows the code', async () => {
    const { app, calls } = fakeApp({
      station_code: [() => ok({ installation: { id: 1, account: 'o' }, preview: 'one-time' }), () => ok({ code: 'ABC-123', expires_at: 'soon' })],
    })
    const s = mcpSource(app)
    const p = await s.plan<PlanBody>('station-code', { org: 'o' }, noop)
    if (!p.ok) throw new Error('plan failed')
    expect(calls[0].args).toEqual({ org: 'o' })
    const a = await s.apply<{ notes: string[] }>(p.value.id!, true, noop)
    if (!a.ok) throw new Error('apply failed')
    expect(calls[1].args).toEqual({ org: 'o', yes: true })
    expect(a.value.notes).toContain('code: ABC-123')
  })

  it('previews and revokes a station, confirmed by the read-back', async () => {
    const { app, calls } = fakeApp({
      station_revoke: [() => ok({ host: { name: 'n' }, preview: 'p' }), () => ok({ state: 'revoked', host: '1:n', still_listed: false })],
    })
    const s = mcpSource(app)
    const p = await s.plan<PlanBody>('station-revoke', { station: '1:n' }, noop)
    if (!p.ok) throw new Error('plan failed')
    expect(calls[0].args).toEqual({ host: '1:n' })
    const a = await s.apply<{ items: { confirmed: boolean }[] }>(p.value.id!, true, noop)
    expect(a.ok && a.value.items[0].confirmed).toBe(true)
    expect(calls[1].args).toEqual({ host: '1:n', yes: true })
  })

  it('shows REVOKE_NOT_CONFIRMED and HOST_NOT_FOUND with their codes', async () => {
    const a = fakeApp({ station_revoke: () => bad('HOST_NOT_FOUND', 'none') })
    expect(await mcpSource(a.app).plan('station-revoke', { station: '1:n' }, noop)).toMatchObject({ ok: false, error: { code: 'HOST_NOT_FOUND' } })
    const b = fakeApp({ station_revoke: [() => ok({ preview: 'p' }), () => bad('REVOKE_NOT_CONFIRMED', 'still')] })
    const s = mcpSource(b.app)
    const p = await s.plan<PlanBody>('station-revoke', { station: '1:n' }, noop)
    expect(await s.apply(p.ok ? p.value.id! : '', true, noop)).toMatchObject({ ok: false, error: { code: 'REVOKE_NOT_CONFIRMED' } })
  })

  it('offers no other command', async () => {
    const r = await mcpSource(fakeApp({}).app).plan('station-add', {}, noop)
    expect(r).toMatchObject({ ok: false, error: { code: 'NOT_OFFERED' } })
    expect(await mcpSource(fakeApp({}).app).sendCode('x', 'y')).toMatchObject({ ok: false, error: { code: 'NOT_OFFERED' } })
  })
})

describe('exclusion answer', () => {
  const preview = {
    ref: 'ref1',
    changes: [
      { item: 'decision', current: 'nobody', after: 'option 2 by me', comment: 'c', no_change: false },
      { item: 'pending', current: 'present', after: 'removed', no_change: false },
    ],
  }
  const url = 'https://github.com/o/r/issues/7'

  it('previews with the option, applies with yes and the ref, and reads back', async () => {
    const { app, calls } = fakeApp({
      exclusion: [() => ok(preview), () => ok({ read_back: { decision: { confirmed: true }, labels: { confirmed: false, remaining: ['pending'] } } })],
    })
    const s = mcpSource(app)
    const p = await s.plan<PlanBody>('resume', { issues: [url], option: 2 }, noop)
    if (!p.ok) throw new Error('plan failed')
    expect(calls[0].args).toEqual({ repo: 'o/r', issue: 7, option: 2 })
    expect(p.value.plan.confirm).toBe(false)
    expect(p.value.plan.steps!.map((x) => x.id)).toEqual(['decision', 'pending'])
    const a = await s.apply<{ items: { id: string; confirmed: boolean }[] }>(p.value.id!, true, noop)
    if (!a.ok) throw new Error('apply failed')
    expect(calls[1].args).toEqual({ repo: 'o/r', issue: 7, option: 2, ref: 'ref1', yes: true })
    expect(a.value.items.map((i) => [i.id, i.confirmed])).toEqual([['decision', true], ['pending', false]])
  })

  it('stops a reply at the preview and shows the refusals with their codes', async () => {
    const { app } = fakeApp({ exclusion: [() => ok(preview), () => bad('RECORD_CHANGED', 'changed')] })
    const s = mcpSource(app)
    const p = await s.plan<PlanBody>('resume', { issues: url, reply: 'my words' }, noop)
    if (!p.ok) throw new Error('plan failed')
    expect(p.value.plan.confirm).toBe(true)
    expect(await s.apply(p.value.id!, true, noop)).toMatchObject({ ok: false, error: { code: 'RECORD_CHANGED' } })
    expect(await mcpSource(fakeApp({ exclusion: () => bad('WRITE_PERMISSION_REQUIRED', 'w') }).app).plan('resume', { issues: [url], option: 1 }, noop)).toMatchObject({
      ok: false,
      error: { code: 'WRITE_PERMISSION_REQUIRED' },
    })
  })

  it('needs one Issue URL and an answer', async () => {
    const s = mcpSource(fakeApp({}).app)
    expect(await s.plan('resume', { issues: [url, url], option: 1 }, noop)).toMatchObject({ ok: false, error: { code: 'invalid_argument' } })
    expect(await s.plan('resume', { issues: [url] }, noop)).toMatchObject({ ok: false, error: { code: 'invalid_argument' } })
  })
})

describe('changeIssues', () => {
  const urls = (n: number) => Array.from({ length: n }, (_, i) => `https://github.com/o/r/issues/${i + 1}`)

  it('batches by 20 and reports only the Issues that reached the state', async () => {
    const { app, calls } = fakeApp({
      pause: (a) => ok({ issues: (a.issues as { repo: string; issue: number }[]).map((i) => ({ ...i, paused: true, pending: false, ...(i.issue === 3 ? { code: 'NOT_CONFIRMED' } : {}) })) }),
    })
    const r = await mcpSource(app).changeIssues('pause', urls(25))
    expect(calls.map((c) => (c.args.issues as unknown[]).length)).toEqual([20, 5])
    if (r.state !== 'done') throw new Error('not done')
    expect(r.changes).toHaveLength(24)
    expect(r.changes.some((c) => c.url.endsWith('/3'))).toBe(false)
    expect(r.changes[0]).toEqual({ url: urls(1)[0], result: 'paused' })
  })

  it('fails with the code of a skipped Issue, and is unknown when the answer never arrived', async () => {
    const skipped: ToolResult = { isError: true, structuredContent: { issues: [{ repo: 'o/r', issue: 1, paused: null, pending: null, code: 'ISSUE_NOT_FOUND' }] } }
    const a = await mcpSource(fakeApp({ resume: () => skipped }).app).changeIssues('resume', urls(1))
    expect(a).toMatchObject({ state: 'failed', error: { code: 'ISSUE_NOT_FOUND' } })
    const lost = await mcpSource({ callServerTool: () => Promise.reject(new Error('closed')) }).changeIssues('pause', urls(1))
    expect(lost.state).toBe('unknown')
    const err: ApiError = { code: 'TOOL_ERROR', message: 'boom' }
    const failed = await mcpSource({ callServerTool: () => Promise.resolve({ isError: true, content: [{ type: 'text', text: 'boom' }] }) }).changeIssues('pause', urls(1))
    expect(failed).toEqual({ state: 'failed', error: err })
    expect((await mcpSource(fakeApp({}).app).changeIssues('pause', ['https://example.com/x'])).state).toBe('failed')
  })
})

describe('local data', () => {
  it('declares that it reads nothing of a machine and has no logs or live stream', () => {
    const s = mcpSource(fakeApp({}).app)
    expect(s.localData).toBe(false)
    expect(s.jobLog).toBeUndefined()
    expect(s.live).toBeUndefined()
  })
})
