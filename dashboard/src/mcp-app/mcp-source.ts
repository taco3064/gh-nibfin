// mcpSource is the data source of the MCP App: it reads and writes through
// the Nibfin Worker's MCP tools, which the host calls for the view
// (Proposal R14.16, R9.12). It reads only the view tool that opened the view
// (readCard) and writes only the answer to a waiting choice, through
// exclusion; everything else is done in the conversation (Proposal R14.3).
// It holds no credential and stores nothing; the only state is the in-memory
// table of previews waiting for their confirm, which lives as long as the
// page.
//
// The answer runs inputs → preview → confirm → progress → read-back
// (Proposal R9.21): a preview calls the tool without the confirmation, which
// writes nothing, so a preview that is cancelled has changed nothing.

import commandFile from '@/app/data/commands.json'
import { englishText, type CardText } from '@/lib/card-text'
import type { DataSource } from '@/lib/data-source'
import type { Command, Plan, PlanBody, Step } from '@/lib/operation'
import type { ApiError, Outcome, PlanOutcome, StreamOutcome } from '@/lib/session'

import { cardCall, cardData, list, rec, text, type CardData, type Rec } from './cards'

// ToolResult is the part of a tool's answer the source reads.
export interface ToolResult {
  isError?: boolean
  structuredContent?: unknown
  content?: { type: string; text?: string }[]
}

// ToolApp is the part of the connection to the host (host-app.ts) the source
// uses.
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
  // text is the translator of the texts the source writes itself: the notes of
  // a card, the words of an answer's items and its own error messages.
  text?: CardText
}

// commandTable is the one translation from the CLI's command definition to a
// tool: the flags and arguments of each command that a tool takes. Names,
// types and help still come from the definition itself (Proposal R5.23).
// `--yes` is never a field: confirmation is the answer's own step.
export const commandTable: Record<string, { flags: string[]; args: string[] }> = {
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

const failure = (code: string, message: string): { ok: false; error: ApiError } => ({ ok: false, error: { code, message } })
const aborted = failure('ABORTED', 'cancelled')
const notOffered = (what: string) => failure('NOT_OFFERED', `${what} is not offered in Claude`)

type Called = { ok: true; value: Rec } | { ok: false; error: ApiError; lost: boolean; data?: Rec } | 'aborted'

const lostCodes = new Set([-32000, -32001])

function errorOf(sc: Rec, result: ToolResult, words: CardText): ApiError {
  const e = rec(sc.error)
  const src = typeof e.code === 'string' ? e : sc
  if (typeof src.code === 'string') return { code: src.code, message: text(src.message) ?? src.code }
  const message = (result.content ?? []).map((c) => c.text).filter(Boolean).join('\n')
  return { code: 'TOOL_ERROR', message: message || words.t('error.toolFailed') }
}

// callTool calls one tool through the host. It answers 'aborted' as soon as
// signal is aborted, and then ignores the answer of the call in flight. A
// rejection that is not a protocol answer is lost: the call may or may not
// have reached the Worker.
async function callTool(app: ToolApp, name: string, args: Rec, words: CardText, signal?: AbortSignal): Promise<Called> {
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
    if (answer.isError) return { ok: false, error: errorOf(sc, answer, words), lost: false, data: sc }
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

// issueRef reads the repository and number of an Issue URL.
export function issueRef(url: string): { repo: string; issue: number } | undefined {
  const m = /^https?:\/\/github\.com\/([^/]+\/[^/]+)\/issues\/(\d+)\/?$/.exec(url.trim())
  return m ? { repo: m[1], issue: Number(m[2]) } : undefined
}

// Entry is a preview waiting for its confirm: the arguments that run it, the
// ref the tool gave to confirm it and what it changes.
interface Entry {
  args: Rec
  ref: string
  steps: Step[]
}

export interface McpSource extends DataSource {
  // readCard reads what the card shows: the view tool that opened the view,
  // with the same arguments, and no other tool.
  readCard: (signal?: AbortSignal) => Promise<Outcome<CardData>>
}

export function mcpSource(app: ToolApp, options: McpSourceOptions = {}): McpSource {
  const words = options.text ?? englishText
  const table = new Map<string, Entry>()
  let counter = 0
  // The opening result seeds the first read, once.
  let seeded = false

  async function readCard(signal?: AbortSignal): Promise<Outcome<CardData>> {
    const opening = await options.opening
    const { tool, args } = cardCall(opening)
    let result = !seeded && opening?.tool === tool ? opening.result : undefined
    seeded = true
    if (!result) {
      const r = await callTool(app, tool, args, words, signal)
      if (r === 'aborted') return aborted
      if (!r.ok) return { ok: false, error: r.error }
      result = r.value
    }
    return { ok: true, value: cardData(tool, result, args, words) }
  }

  async function planExclusion(body: Rec, signal?: AbortSignal): Promise<PlanOutcome<PlanBody>> {
    const issues = typeof body.issues === 'string' ? [body.issues] : list<string>(body.issues)
    const ref = issues.length === 1 ? issueRef(issues[0]) : undefined
    if (!ref) return failure('invalid_argument', 'answer one Issue, given as its URL')
    const answer = body.option !== undefined ? { option: body.option } : text(body.reply) !== undefined ? { reply: body.reply } : undefined
    if (!answer) return failure('invalid_argument', 'give an option or a reply')
    const args = { ...ref, ...answer }
    const r = await callTool(app, 'exclusion', args, words, signal)
    if (r === 'aborted') return aborted
    if (!r.ok) return { ok: false, error: r.error }
    const token = text(r.value.ref)
    if (!token) return failure('NO_REF', words.t('error.noRef'))
    const steps: Step[] = list<Rec>(r.value.changes).map((c, i) => ({
      id: text(c.item) ?? `change-${i}`,
      action: c.item === 'decision' ? words.t('step.comment') : words.t('step.removeLabel'),
      target: c.item === 'decision' ? `${ref.repo}#${ref.issue}` : words.t('step.labelTarget', { item: text(c.item) ?? '', target: `${ref.repo}#${ref.issue}` }),
      ...(text(c.comment) ? { detail: text(c.comment) } : {}),
      current: text(c.current),
      next: text(c.after),
      noChange: c.no_change === true,
      afterStart: false,
    }))
    const notes = text(r.value.preview) ? [text(r.value.preview)!] : []
    // The tool has not written anything yet: a preview is read-only.
    const id = `mcp-plan-${++counter}`
    table.set(id, { args, ref: token, steps })
    // An option is answered at once; a reply stops at the exact comment.
    const plan: Plan = { operation: 'resume', steps, notes, confirm: answer.reply !== undefined, readOnly: false }
    return { ok: true, value: { id, plan } }
  }

  async function applyExclusion(e: Entry, signal?: AbortSignal): Promise<StreamOutcome<unknown>> {
    const r = await callTool(app, 'exclusion', { ...e.args, ref: e.ref, yes: true }, words, signal)
    if (r === 'aborted') return { ...aborted, unknown: true }
    if (!r.ok) return r.lost ? { ok: false, error: r.error, unknown: true } : { ok: false, error: r.error }
    const back = rec(r.value.read_back)
    const remaining = list<string>(rec(back.labels).remaining)
    const items = e.steps.map((s) => ({
      id: s.id,
      action: s.action,
      target: s.target,
      confirmed: s.id === 'decision' ? rec(back.decision).confirmed === true : rec(back.labels).confirmed === true && !remaining.includes(s.id),
    }))
    return { ok: true, value: { items } }
  }

  return {
    localData: false,
    readCard,
    commands: () => Promise.resolve({ ok: true, value: runnableCommands() }),
    readStatus: () => Promise.resolve(notOffered('the status view')),
    plan(command, body, _onEvent, signal) {
      if (command !== 'resume') return Promise.resolve(notOffered(command))
      return planExclusion(rec(body), signal) as Promise<PlanOutcome<never>>
    },
    async apply(planId, _confirm, _onEvent, signal) {
      const e = table.get(planId)
      if (!e) return { ...failure('PLAN_GONE', words.t('error.planGone')), status: 404 } as never
      table.delete(planId)
      return (await applyExclusion(e, signal)) as never
    },
    dropPlan(planId) {
      table.delete(planId)
      return Promise.resolve()
    },
    sendCode: () => Promise.resolve(notOffered('login')),
    changeIssues: (action) => Promise.resolve({ state: 'failed', error: notOffered(action).error }),
  }
}
