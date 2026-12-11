// mcpSource is the data source of the MCP App: it reads and writes through
// the Nibfin Worker's MCP tools, which the host calls for the view
// (Proposal R14.16, R9.12). It holds no credential and stores nothing; the
// only state is the in-memory table of previews waiting for their confirm,
// which lives as long as the page.
//
// Every write runs inputs → preview → confirm → progress → read-back
// (Proposal R9.21): a preview calls its tool without the confirmation, which
// writes nothing, so a preview that is cancelled has changed nothing.

import commandFile from '@/app/data/commands.json'
import type { DataSource } from '@/lib/data-source'
import type { Action, Change, ChangeOutcome } from '@/lib/issue'
import type { Command, Plan, PlanBody, Step } from '@/lib/operation'
import type { ApiError, PlanOutcome, StreamLine, StreamOutcome } from '@/lib/session'
import type { PersonView, WorkerReport } from '@/lib/status'

import { failedWorker, list, nibfinOf, personView, rec, repoView, text, type Rec } from './views'

// ToolResult is the part of a tool's answer the source reads.
export interface ToolResult {
  isError?: boolean
  structuredContent?: unknown
  content?: { type: string; text?: string }[]
}

// ToolApp is the part of the ext-apps App the source uses.
export interface ToolApp {
  callServerTool(params: { name: string; arguments?: Record<string, unknown> }): Promise<ToolResult>
}

// Opening is the tool call that opened the view and its result. The first
// read of the matching view uses it instead of calling the tool again.
export interface Opening {
  tool: string
  args: Rec
  result?: Rec
}

export interface McpSourceOptions {
  // opening resolves once the host has sent the opening tool's result, or
  // with undefined when the view was not opened by a tool.
  opening?: Promise<Opening | undefined>
}

// commandTable is the one translation from the CLI's command definition to a
// tool: the flags and arguments of each command that a tool takes. Names,
// types and help still come from the definition itself (Proposal R5.23).
// `--yes` is never a field: confirmation is the dialog's own step.
export const commandTable: Record<string, { flags: string[]; args: string[] }> = {
  init: { flags: ['repo'], args: [] },
  setup: { flags: ['org'], args: [] },
  'station-code': { flags: ['org'], args: [] },
  'station-revoke': { flags: ['org'], args: ['station'] },
  pause: { flags: ['repo'], args: ['issue'] },
  resume: { flags: ['option', 'reply', 'repo'], args: ['issue'] },
}

// runnableCommands are the entries of the CLI's definition the source can
// run, each with only the flags and arguments its tool takes.
export function runnableCommands(file: readonly Command[] = commandFile as unknown as Command[]): Command[] {
  const out: Command[] = []
  for (const c of file) {
    const t = c.api ? commandTable[c.api] : undefined
    if (!t) continue
    out.push({
      ...c,
      flags: (c.flags ?? []).filter((f) => t.flags.includes(f.name)),
      args: (c.args ?? []).filter((a) => t.args.includes(a.name)),
    })
  }
  return out
}

const maxRounds = 4
const maxInstallations = 5
const batch = 20

const failure = (code: string, message: string): { ok: false; error: ApiError } => ({ ok: false, error: { code, message } })
const aborted = failure('ABORTED', 'cancelled')

type Called = { ok: true; value: Rec } | { ok: false; error: ApiError; lost: boolean; data?: Rec } | 'aborted'

const lostCodes = new Set([-32000, -32001])

function errorOf(sc: Rec, result: ToolResult): ApiError {
  const e = rec(sc.error)
  const src = typeof e.code === 'string' ? e : sc
  if (typeof src.code === 'string') return { code: src.code, message: text(src.message) ?? src.code }
  const message = (result.content ?? []).map((c) => c.text).filter(Boolean).join('\n')
  return { code: 'TOOL_ERROR', message: message || 'the tool failed' }
}

// callTool calls one tool through the host. It answers 'aborted' as soon as
// signal is aborted, and then ignores the answer of the call in flight. A
// rejection that is not a protocol answer is lost: the call may or may not
// have reached the Worker.
async function callTool(app: ToolApp, name: string, args: Rec, signal?: AbortSignal): Promise<Called> {
  if (signal?.aborted) return 'aborted'
  const clean = Object.fromEntries(Object.entries(args).filter(([, v]) => v !== undefined))
  let stop: (() => void) | undefined
  const stopped = new Promise<'aborted'>((resolve) => {
    stop = () => resolve('aborted')
    signal?.addEventListener('abort', stop, { once: true })
  })
  try {
    const answer = await Promise.race([app.callServerTool({ name, arguments: clean }), stopped])
    if (answer === 'aborted' || signal?.aborted) return 'aborted'
    const sc = rec(answer.structuredContent)
    if (answer.isError) return { ok: false, error: errorOf(sc, answer), lost: false, data: sc }
    return { ok: true, value: sc }
  } catch (e) {
    if (signal?.aborted) return 'aborted'
    const code = (e as { code?: unknown } | null)?.code
    const message = e instanceof Error ? e.message : String(e)
    const lost = typeof code !== 'number' || lostCodes.has(code)
    return { ok: false, error: { code: typeof code === 'number' ? String(code) : 'CALL_FAILED', message }, lost }
  } finally {
    if (stop) signal?.removeEventListener('abort', stop)
  }
}

// ownerRepo reads OWNER/REPO, also as github.com/OWNER/REPO or a URL.
export function ownerRepo(v: string): string | undefined {
  const m = /^(?:https?:\/\/)?(?:github\.com\/)?([^/\s]+\/[^/\s]+?)(?:\/.*)?$/.exec(v.trim())
  return m?.[1]
}

// issueRef reads the repository and number of an Issue URL.
export function issueRef(url: string): { repo: string; issue: number } | undefined {
  const m = /^https?:\/\/github\.com\/([^/]+\/[^/]+)\/issues\/(\d+)\/?$/.exec(url.trim())
  return m ? { repo: m[1], issue: Number(m[2]) } : undefined
}

// Entry is a preview waiting for its confirm: the tool and arguments that
// run it and the tool's own confirmation value (a plan hash or a ref).
interface Entry {
  command: string
  tool: string
  args: Rec
  token?: string
  discovery?: string
  steps: Step[]
}

type Event = (l: StreamLine) => void

function stepOf(s: Rec, i: number): Step {
  const id = text(s.id) ?? `step-${i}`
  return {
    id,
    action: text(s.action) ?? '',
    target: text(s.target) ?? id,
    ...(text(s.detail) ? { detail: text(s.detail) } : {}),
    ...(text(s.current) !== undefined ? { current: text(s.current) } : {}),
    ...(text(s.next) !== undefined ? { next: text(s.next) } : {}),
    noChange: s.noChange === true,
    afterStart: false,
  }
}

const noStationNote = 'None of your stations serves this installation. Run gh nibfin init on the station’s machine to make one serve it.'

export function mcpSource(app: ToolApp, options: McpSourceOptions = {}): DataSource {
  const table = new Map<string, Entry>()
  let counter = 0
  // The opening result seeds the first read of its view, once.
  let opening = options.opening
  const seeded = async (tool: string, match?: (o: Opening) => boolean): Promise<Rec | undefined> => {
    const o = await opening
    if (!o || o.tool !== tool || !o.result || (match && !match(o))) return undefined
    opening = undefined
    return o.result
  }
  const remember = (e: Entry): string => {
    const id = `mcp-plan-${++counter}`
    table.set(id, e)
    return id
  }

  async function readPerson(onPartial: (r: unknown, loading: string[]) => void, signal?: AbortSignal): Promise<StreamOutcome<PersonView>> {
    let person = await seeded('view_person')
    if (!person) {
      const r = await callTool(app, 'view_person', {}, signal)
      if (r === 'aborted') return { ...aborted, unknown: true }
      if (!r.ok) return r
      person = r.value
    }
    const view = personView(person)
    onPartial({ ...view, nibfin: nibfinOf([]) }, ['nibfin'])
    // The Station view: the installations the user reaches, one view_hosts
    // call each, at most five.
    const who = await callTool(app, 'whoami', {}, signal)
    if (who === 'aborted') return { ...aborted, unknown: true }
    if (!who.ok) return { ok: true, value: { ...view, nibfin: nibfinOf([], who.error) } }
    const found = list<Rec>(who.value.installations)
    const installations = found.slice(0, maxInstallations).map((i) => ({
      id: typeof i.id === 'number' ? i.id : undefined,
      account: text(rec(i.account).login) ?? text(i.account),
    }))
    // An opening view_hosts without org still answers for the installation it
    // names in its own result (owner or installation id).
    const sameInstallation = (o: Opening, inst: { id?: number; account?: string }): boolean => {
      const same = (a: string | undefined, b: string | undefined) => !!a && !!b && a.toLowerCase() === b.toLowerCase()
      if (same(text(o.args.org), inst.account)) return true
      const res = o.result ?? {}
      if (same(text(res.owner), inst.account)) return true
      return inst.id !== undefined && res.installation === inst.id
    }
    const workers: WorkerReport[] = []
    for (const [n, inst] of installations.entries()) {
      let report = await seeded('view_hosts', (o) => sameInstallation(o, inst))
      if (!report) {
        const r = await callTool(app, 'view_hosts', { org: inst.account }, signal)
        if (r === 'aborted') return { ...aborted, unknown: true }
        report = r.ok ? r.value : undefined
        if (!r.ok) workers.push(failedWorker('', inst.id, inst.account, r.error))
      }
      if (report) workers.push(report as unknown as WorkerReport)
      const rest = installations.length - n - 1
      onPartial({ ...view, nibfin: nibfinOf([...workers]) }, rest > 0 ? ['nibfin'] : [])
    }
    for (const extra of found.slice(maxInstallations)) {
      const account = text(rec(extra.account).login) ?? text(extra.account)
      const error = { code: 'NOT_READ', message: `only ${maxInstallations} installations are read` }
      workers.push(failedWorker('', typeof extra.id === 'number' ? extra.id : undefined, account, error))
    }
    return { ok: true, value: { ...view, nibfin: nibfinOf(workers) } }
  }

  async function readRepo(repo: string, signal?: AbortSignal) {
    const name = ownerRepo(repo)
    if (!name) return failure('invalid_argument', `${repo} is not OWNER/REPO`)
    let result = await seeded('view_repo', (o) => (ownerRepo(text(o.args.repo) ?? '') ?? '').toLowerCase() === name.toLowerCase())
    if (!result) {
      const r = await callTool(app, 'view_repo', { repo: name }, signal)
      if (r === 'aborted') return { ...aborted, unknown: true }
      if (!r.ok) return r
      result = r.value
    }
    return { ok: true as const, value: repoView(result) }
  }

  // ---- previews ----

  async function planInit(body: Rec, onEvent: Event, signal?: AbortSignal): Promise<PlanOutcome<PlanBody>> {
    const repo = ownerRepo(text(body.repo) ?? '')
    if (!repo) return failure('invalid_argument', 'repo must be OWNER/REPO')
    let discovery: string | undefined
    for (let round = 1; round <= maxRounds; round++) {
      onEvent({ event: 'checking', check: round === 1 ? 'Reading the repository' : `Reading the repository, round ${round}` })
      const r = await callTool(app, 'init', { repo, discovery }, signal)
      if (r === 'aborted') return aborted
      if (!r.ok) return { ok: false, error: r.error }
      const steps = list<Rec>(r.value.steps).map(stepOf)
      // The items checked so far, with their results.
      onEvent({ event: 'checked', steps })
      const hash = text(r.value.hash)
      if (hash) {
        const notes = [...list<string>(r.value.notes), ...(r.value.stations === 0 ? [noStationNote] : [])]
        const plan: Plan = { operation: 'init', repo, steps, notes, confirm: true, readOnly: false }
        if (signal?.aborted) return aborted
        const id = remember({ command: 'init', tool: 'init', args: { repo }, token: hash, discovery: text(r.value.discovery), steps })
        return { ok: true, value: { id, plan } }
      }
      discovery = text(r.value.discovery)
      if (!discovery) return failure('PLAN_INCOMPLETE', 'the plan is incomplete; open init again')
    }
    return failure('PLAN_INCOMPLETE', 'the plan did not fit in four requests; open init again')
  }

  async function planSetup(body: Rec, signal?: AbortSignal): Promise<PlanOutcome<PlanBody>> {
    const r = await callTool(app, 'setup', { org: text(body.org) }, signal)
    if (r === 'aborted') return aborted
    if (!r.ok) return { ok: false, error: r.error }
    const v = r.value
    const installed = v.installed === true
    const account = text(body.org) ?? 'your account'
    const notes = [
      ...(text(v.install_url) ? [`Install the Nibfin App: ${text(v.install_url)}`] : []),
      ...(text(v.accept_url) ? [`Accept its permissions: ${text(v.accept_url)}`] : []),
    ]
    const step: Step = {
      id: 'setup',
      action: 'check',
      target: `Nibfin App for ${account}`,
      current: installed ? 'installed' : 'not installed',
      noChange: true,
      afterStart: false,
    }
    const plan: Plan = { operation: 'setup', steps: [step], notes, confirm: false, readOnly: true }
    return { ok: true, value: { plan, result: { items: [{ id: 'setup', action: 'check', target: step.target, confirmed: installed }], notes } } }
  }

  async function planGuarded(
    command: string,
    tool: string,
    args: Rec,
    steps: (v: Rec) => Step[],
    confirm: boolean,
    signal?: AbortSignal,
    extra?: (v: Rec) => Partial<Entry> | ApiError,
  ): Promise<PlanOutcome<PlanBody>> {
    const r = await callTool(app, tool, args, signal)
    if (r === 'aborted') return aborted
    if (!r.ok) return { ok: false, error: r.error }
    const more = extra?.(r.value) ?? {}
    if ('code' in more && 'message' in more) return { ok: false, error: more as ApiError }
    const s = steps(r.value)
    const notes = text(r.value.preview) ? [text(r.value.preview)!] : []
    // The tool has not written anything yet: a preview is read-only.
    const id = remember({ command, tool, args, steps: s, ...(more as Partial<Entry>) })
    return { ok: true, value: { id, plan: { operation: command, steps: s, notes, confirm, readOnly: false } } }
  }

  function planExclusion(body: Rec, signal?: AbortSignal): Promise<PlanOutcome<PlanBody>> {
    const issues = typeof body.issues === 'string' ? [body.issues] : list<string>(body.issues)
    const ref = issues.length === 1 ? issueRef(issues[0]) : undefined
    if (!ref) return Promise.resolve(failure('invalid_argument', 'answer one Issue, given as its URL'))
    const answer = body.option !== undefined ? { option: body.option } : text(body.reply) !== undefined ? { reply: body.reply } : undefined
    if (!answer) return Promise.resolve(failure('invalid_argument', 'give an option or a reply'))
    const args = { ...ref, ...answer }
    return planGuarded(
      'resume',
      'exclusion',
      args,
      (v) =>
        list<Rec>(v.changes).map((c, i) => ({
          id: text(c.item) ?? `change-${i}`,
          action: c.item === 'decision' ? 'comment' : 'remove label',
          target: c.item === 'decision' ? `${ref.repo}#${ref.issue}` : `${text(c.item)} on ${ref.repo}#${ref.issue}`,
          ...(text(c.comment) ? { detail: text(c.comment) } : {}),
          current: text(c.current),
          next: text(c.after),
          noChange: c.no_change === true,
          afterStart: false,
        })),
      // An option is answered at once; a reply stops at the exact comment.
      answer.reply !== undefined,
      signal,
      (v) => (text(v.ref) ? { token: text(v.ref) } : { code: 'NO_REF', message: 'the preview gave no ref to confirm' }),
    )
  }

  function planStation(command: 'station-code' | 'station-revoke', body: Rec, signal?: AbortSignal) {
    if (command === 'station-code') {
      const args = { org: text(body.org) }
      return planGuarded(command, 'station_code', args, (v) => [
        {
          id: 'station-code',
          action: 'create',
          target: `registration code for ${text(rec(v.installation).account) ?? text(body.org) ?? 'your account'}`,
          current: 'none',
          next: 'a one-time code',
          noChange: false,
          afterStart: false,
        },
      ], true, signal)
    }
    const host = text(body.station)
    if (!host) return Promise.resolve(failure('invalid_argument', 'station is required, as <user id>:<name>'))
    return planGuarded(command, 'station_revoke', { host, org: text(body.org) }, () => [
      { id: 'station-revoke', action: 'revoke', target: host, current: 'listed', next: 'revoked', noChange: false, afterStart: false },
    ], true, signal)
  }

  // ---- applies ----

  async function applyInit(e: Entry, onEvent: Event, signal?: AbortSignal): Promise<StreamOutcome<unknown>> {
    let discovery = e.discovery
    const byId = new Map(e.steps.map((s) => [s.id, s]))
    for (let round = 1; round <= maxRounds; round++) {
      const r = await callTool(app, 'init', { ...e.args, hash: e.token, discovery }, signal)
      // Calls already answered may have written steps; the next preview shows
      // them as no change needed.
      if (r === 'aborted') return { ...aborted, unknown: true }
      if (!r.ok) {
        if (r.lost) return { ok: false, error: r.error, unknown: true }
        return { ok: false, error: r.error }
      }
      const { apply, readback } = r.value
      if (apply === undefined) {
        // The tool answered a new plan: carry it, so the dialog shows what
        // would change now and the user plans again.
        const steps = list<Rec>(r.value.steps).map(stepOf)
        const notes = [...list<string>(r.value.notes), ...(r.value.stations === 0 ? [noStationNote] : [])]
        const plan: Plan = { operation: 'init', repo: text(e.args.repo) ?? '', steps, notes, confirm: true, readOnly: false }
        return {
          ok: false,
          error: { code: 'PLAN_CHANGED', message: 'the repository changed since the preview; preview init again' },
          result: {
            items: steps.map((s) => ({ id: s.id, action: s.action, target: s.target, confirmed: false })),
            notes,
            plan,
            hash: text(r.value.hash),
          },
        }
      }
      for (const s of list<Rec>(rec(apply).steps)) {
        const id = text(s.id)
        if (id && s.done === true) onEvent({ event: 'progress', progress: { id, action: byId.get(id)?.action ?? '', target: byId.get(id)?.target ?? id, phase: 'done' } })
      }
      const back = rec(readback)
      const partial = rec(apply).state === 'partial' || readback === undefined || back.state === 'partial'
      discovery = text(back.discovery) ?? text(rec(apply).discovery) ?? discovery
      if (partial) continue
      const items = list<Rec>(back.steps).map((s) => {
        const id = text(s.id) ?? ''
        return { id, action: byId.get(id)?.action ?? text(s.action) ?? '', target: byId.get(id)?.target ?? text(s.target) ?? id, confirmed: s.confirmed === true }
      })
      const notes = [...list<string>(back.notes), ...(back.stations === 0 ? [noStationNote] : [])]
      return { ok: true, value: { items, notes } }
    }
    return failure('APPLY_INCOMPLETE', 'init did not finish in four requests; open init again to finish')
  }

  async function applyGuarded(e: Entry, signal?: AbortSignal): Promise<StreamOutcome<unknown>> {
    const r = await callTool(app, e.tool, { ...e.args, ...(e.token ? { ref: e.token } : {}), yes: true }, signal)
    if (r === 'aborted') return { ...aborted, unknown: true }
    if (!r.ok) return r.lost ? { ok: false, error: r.error, unknown: true } : { ok: false, error: r.error }
    const v = r.value
    const first = e.steps[0]
    switch (e.command) {
      case 'station-code':
        return {
          ok: true,
          value: {
            items: [{ id: first.id, action: first.action, target: first.target, confirmed: true }],
            notes: Object.entries(v).filter(([, x]) => typeof x === 'string' || typeof x === 'number').map(([k, x]) => `${k}: ${String(x)}`),
          },
        }
      case 'station-revoke':
        return { ok: true, value: { items: [{ id: first.id, action: first.action, target: first.target, confirmed: v.still_listed === false }] } }
      default: {
        const back = rec(v.read_back)
        const remaining = list<string>(rec(back.labels).remaining)
        const items = e.steps.map((s) => ({
          id: s.id,
          action: s.action,
          target: s.target,
          confirmed: s.id === 'decision' ? rec(back.decision).confirmed === true : rec(back.labels).confirmed === true && !remaining.includes(s.id),
        }))
        return { ok: true, value: { items } }
      }
    }
  }

  // ---- pause and resume ----

  async function changeIssues(action: Action, urls: readonly string[]): Promise<ChangeOutcome> {
    const refs = urls.map((u) => ({ url: u, ref: issueRef(u) }))
    const bad = refs.find((r) => !r.ref)
    if (bad) return { state: 'failed', error: { code: 'invalid_argument', message: `${bad.url} is not an Issue URL` } }
    const changes: Change[] = []
    for (let i = 0; i < refs.length; i += batch) {
      const part = refs.slice(i, i + batch)
      const r = await callTool(app, action, { issues: part.map((p) => p.ref) })
      if (r === 'aborted') return { state: 'failed', error: aborted.error }
      const data = r.ok ? r.value : r.data
      const outcomes = list<Rec>(data?.issues)
      if (!r.ok && outcomes.length === 0) return { state: r.lost ? 'unknown' : 'failed', error: r.error }
      for (const o of outcomes) {
        const hit = part.find((p) => p.ref!.repo.toLowerCase() === text(o.repo)?.toLowerCase() && p.ref!.issue === o.issue)
        if (hit && o.code === undefined) changes.push({ url: hit.url, result: action === 'pause' ? 'paused' : 'resumed' })
      }
      // Every Issue of the batch was skipped: the first one's code says why.
      const first = outcomes.find((o) => typeof o.code === 'string')
      if (!r.ok) {
        const error = first ? { code: first.code as string, message: `${text(first.repo)}#${String(first.issue)}: ${first.code as string}` } : r.error
        return { state: 'failed', error }
      }
    }
    return { state: 'done', changes }
  }

  return {
    localData: false,
    commands: () => Promise.resolve({ ok: true, value: runnableCommands() }),
    readStatus: (repo, onPartial, signal) => (repo ? readRepo(repo, signal) : readPerson(onPartial, signal)) as Promise<StreamOutcome<never>>,
    async plan(command, body, onEvent, signal) {
      const b = rec(body)
      switch (command) {
        case 'init':
          return planInit(b, onEvent, signal) as Promise<PlanOutcome<never>>
        case 'setup':
          return planSetup(b, signal) as Promise<PlanOutcome<never>>
        case 'station-code':
        case 'station-revoke':
          return planStation(command, b, signal) as Promise<PlanOutcome<never>>
        case 'resume':
          return planExclusion(b, signal) as Promise<PlanOutcome<never>>
        default:
          return failure('NOT_OFFERED', `${command} is not offered in Claude`)
      }
    },
    async apply(planId, _confirm, onEvent, signal) {
      const e = table.get(planId)
      if (!e) return { ...failure('PLAN_GONE', 'the preview is gone; preview again'), status: 404 } as never
      table.delete(planId)
      const out = e.command === 'init' ? await applyInit(e, onEvent, signal) : await applyGuarded(e, signal)
      return out as never
    },
    dropPlan(planId) {
      table.delete(planId)
      return Promise.resolve()
    },
    sendCode: () => Promise.resolve(failure('NOT_OFFERED', 'login is not offered in Claude')),
    changeIssues,
  }
}
