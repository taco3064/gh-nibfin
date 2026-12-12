import { describe, expect, it } from 'vitest'

import type { Command, PlanBody } from '@/lib/operation'
import type { ApiError } from '@/lib/session'

import commandFile from '@/app/data/commands.json'
import { commandTable, issueRef, mcpSource, runnableCommands, type ToolApp, type ToolResult } from './mcp-source'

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
  it('lists only the answer to a waiting choice, with only the flags and arguments they take', async () => {
    const r = await mcpSource(fakeApp({}).app).commands()
    if (!r.ok) throw new Error('commands failed')
    expect(r.value.map((c) => c.api)).toEqual(['resume'])
    expect(r.value[0].flags?.map((f) => f.name).sort()).toEqual(['option', 'reply', 'repo'])
    expect(r.value[0].args?.map((a) => a.name)).toEqual(['issue'])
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

describe('issueRef', () => {
  it('reads Issue URLs', () => {
    expect(issueRef('https://github.com/o/r/issues/7')).toEqual({ repo: 'o/r', issue: 7 })
    expect(issueRef('https://github.com/o/r/pull/7')).toBeUndefined()
  })
})

describe('readCard', () => {
  const person = { user: 'me', repos: [{ repo: 'o/r', permission: 'WRITE', issues: [issue] }], truncated: false }

  it.each([
    ['view_person', {}],
    ['view_repo', { repo: 'o/r' }],
    ['view_hosts', { org: 'o' }],
  ])('takes the first read from the %s result and refreshes with the same arguments', async (tool, args) => {
    const { app, calls } = fakeApp({ [tool]: () => ok(person) })
    const s = mcpSource(app, { opening: Promise.resolve({ tool, args, result: person }) })
    expect((await s.readCard()).ok).toBe(true)
    expect(calls).toHaveLength(0)
    expect((await s.readCard()).ok).toBe(true)
    expect((await s.readCard()).ok).toBe(true)
    expect(calls).toEqual([{ name: tool, args }, { name: tool, args }])
  })

  it('calls the opening tool when its result did not arrive, and shows yourself without a view tool', async () => {
    const late = fakeApp({ view_repo: () => ok({ repo: 'o/r', issues: [] }) })
    const r = await mcpSource(late.app, { opening: Promise.resolve({ tool: 'view_repo', args: { repo: 'o/r' } }) }).readCard()
    expect(r).toMatchObject({ ok: true, value: { scope: { kind: 'repo', repo: 'o/r' } } })
    expect(late.calls).toEqual([{ name: 'view_repo', args: { repo: 'o/r' } }])
    for (const opening of [undefined, { tool: 'init', args: { repo: 'o/r' }, result: {} }]) {
      const none = fakeApp({ view_person: () => ok(person) })
      expect(await mcpSource(none.app, { opening: Promise.resolve(opening) }).readCard()).toMatchObject({ ok: true, value: { scope: { kind: 'person', user: 'me' } } })
      expect(none.calls).toEqual([{ name: 'view_person', args: {} }])
    }
  })

  it('maps an error result, a rejected call and an abort to an error', async () => {
    const a = fakeApp({ view_person: () => bad('NOT_INSTALLED', 'no app') })
    expect(await mcpSource(a.app).readCard()).toMatchObject({ ok: false, error: { code: 'NOT_INSTALLED', message: 'no app' } })
    const rejected = mcpSource({ callServerTool: () => Promise.reject(Object.assign(new Error('bad args'), { code: -32602 })) }).readCard()
    expect(await rejected).toMatchObject({ ok: false, error: { code: '-32602', message: 'bad args' } })
    const ac = new AbortController()
    ac.abort()
    const b = fakeApp({})
    expect(await mcpSource(b.app).readCard(ac.signal)).toMatchObject({ ok: false, error: { code: 'ABORTED' } })
    expect(b.calls).toHaveLength(0)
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

  it('keeps no plan when the preview is cancelled or dropped', async () => {
    let release: (r: ToolResult) => void = noop
    const app: ToolApp = { callServerTool: () => new Promise((r) => (release = r)) }
    const s = mcpSource(app)
    const ac = new AbortController()
    const pending = s.plan<PlanBody>('resume', { issues: [url], option: 1 }, noop, ac.signal)
    ac.abort()
    expect(await pending).toMatchObject({ ok: false, error: { code: 'ABORTED' } })
    release(ok(preview))
    // The late answer left no plan: nothing can be applied.
    expect(await s.apply('mcp-plan-1', true, noop)).toMatchObject({ ok: false, error: { code: 'PLAN_GONE' } })

    const { app: other, calls } = fakeApp({ exclusion: () => ok(preview) })
    const t = mcpSource(other)
    const p = await t.plan<PlanBody>('resume', { issues: [url], option: 1 }, noop)
    const id = p.ok ? p.value.id! : ''
    await t.dropPlan(id)
    expect(await t.apply(id, true, noop)).toMatchObject({ ok: false, error: { code: 'PLAN_GONE' } })
    expect(calls).toHaveLength(1)
  })

  it('maps a lost apply answer to unknown', async () => {
    let n = 0
    const app: ToolApp = {
      callServerTool: () => (n++ === 0 ? Promise.resolve(ok(preview)) : Promise.reject(new Error('closed'))),
    }
    const s = mcpSource(app)
    const p = await s.plan<PlanBody>('resume', { issues: [url], option: 1 }, noop)
    expect(await s.apply(p.ok ? p.value.id! : '', true, noop)).toMatchObject({ ok: false, unknown: true })
  })
})

describe('what the card does not offer', () => {
  it('runs no other command, login, pause, resume or status view, and calls no tool for them', async () => {
    const { app, calls } = fakeApp({})
    const s = mcpSource(app)
    for (const command of ['init', 'setup', 'station-code', 'station-revoke']) {
      expect(await s.plan(command, {}, noop)).toMatchObject({ ok: false, error: { code: 'NOT_OFFERED' } })
    }
    const error: ApiError = { code: 'NOT_OFFERED', message: 'pause is not offered in Claude' }
    expect(await s.changeIssues('pause', ['https://github.com/o/r/issues/7'])).toEqual({ state: 'failed', error })
    expect(await s.sendCode('x', 'y')).toMatchObject({ ok: false, error: { code: 'NOT_OFFERED' } })
    expect(await s.readStatus('', noop)).toMatchObject({ ok: false, error: { code: 'NOT_OFFERED' } })
    expect(calls).toHaveLength(0)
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
