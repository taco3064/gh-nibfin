import { CircleAlert, CircleCheck, CircleHelp, CircleStop, LoaderCircle } from 'lucide-react'
import { useEffect, useMemo, useReducer, useRef, useState, type ComponentProps, type ReactNode } from 'react'

import { tones, type Tone } from '@/components/issue/tones'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { useCardText, type CardText } from '@/lib/card-text'
import { useDataSource } from '@/lib/data-source'
import {
  afterPlan,
  applyAtOnce,
  blockedChanges,
  changingCount,
  elapsedSeconds,
  fieldsOf,
  initialRun,
  initialValues,
  readBackNotes,
  requestBody,
  runReducer,
  summary,
  unconfirmedBlocked,
  type Command,
  type FieldValue,
  type OpResult,
  type Phase,
  type PlanBody,
  type ProgressEvent,
  type Step,
  type Summary,
  type Values,
} from '@/lib/operation'
import { endsAt, loginReducer, running, timeoutReason, waiting, type LoginStep } from '@/lib/login'
import type { ApiError } from '@/lib/session'
import { cn } from '@/lib/utils'

import { LoginPanel } from './login-panel'
import { OperationFields, type FieldInputs } from './operation-fields'
import { BlockedMessage, Notes, OperationItems } from './operation-items'

export interface OperationDialogProps {
  command: Command
  open: boolean
  onOpenChange: (open: boolean) => void
  // onFinished is called once the dialog closes after an apply was sent,
  // whatever its outcome, so the opener can read the status again.
  onFinished?: () => void
  // initial replaces the defaults of the fields with its keys; keys no field
  // has are ignored. Openers find the keys through the schema.
  initial?: Values
  // title replaces the command path as the dialog title.
  title?: string
  // intro is shown above the inputs and stays above progress and read-back.
  intro?: ReactNode
  // inputs renders some fields in place of their default input.
  inputs?: FieldInputs
  // confirm false applies a stored plan that asks no confirmation right
  // after it is planned, with no preview stop (Proposal R9.21: resume is not
  // confirmed). A plan that asks for confirmation still stops at the
  // preview. The default is true: every plan stops at the preview. A
  // function decides it from the input values, for an opener whose inputs
  // send different kinds of change.
  confirm?: boolean | ((values: Values) => boolean)
  // labels names the inputs' send button and the preview's apply button
  // for the input values; a label left out keeps its default.
  labels?: (values: Values) => ActionLabels
}

export interface ActionLabels {
  submit?: string
  apply?: string
}

// Surface is the frame the operation is shown in: its parts and the classes
// of its body. Only the frame differs between surfaces; the state, the
// requests, the phases and the buttons are one implementation.
interface Surface {
  Content: (props: ComponentProps<typeof DialogContent> & { 'data-phase': Phase }) => ReactNode
  Header: (props: { children: ReactNode }) => ReactNode
  Title: (props: { children: ReactNode }) => ReactNode
  Description: (props: { children: ReactNode }) => ReactNode
  Footer: (props: { children: ReactNode }) => ReactNode
  body: string
  // applying is shown while an apply runs, outside a login wait. Only the
  // inline surface, which the in-chat cards use, has its text in the string
  // table.
  applying: (text: CardText) => string
}

const dialogSurface: Surface = {
  Content: (props) => <DialogContent {...props} />,
  Header: ({ children }) => <DialogHeader className="gap-3 pr-8 text-left">{children}</DialogHeader>,
  Title: ({ children }) => <DialogTitle className="break-words">{children}</DialogTitle>,
  Description: ({ children }) => <DialogDescription className="break-words">{children}</DialogDescription>,
  Footer: ({ children }) => <DialogFooter>{children}</DialogFooter>,
  body: '-mx-6 flex min-h-0 flex-col gap-4 overflow-y-auto px-6 py-1 outline-none',
  applying: () => 'Applying. The dialog stays open until the result is read back.',
}

// The inline surface is part of the page: it has no fixed position, no
// maximum height tied to the viewport and no scroll of its own, so a frame
// whose height follows the page shows all of it.
const inlineSurface: Surface = {
  Content: (props) => (
    <div data-slot="operation-inline" data-phase={props['data-phase']} className="flex min-w-0 flex-col gap-4">
      {props.children}
    </div>
  ),
  Header: ({ children }) => <div className="flex flex-col gap-2">{children}</div>,
  Title: ({ children }) => <h3 className="text-base font-semibold break-words">{children}</h3>,
  Description: ({ children }) => <p className="text-sm break-words text-muted-foreground">{children}</p>,
  Footer: ({ children }) => <div className="flex flex-wrap justify-end gap-2">{children}</div>,
  body: 'flex min-w-0 flex-col gap-4 outline-none',
  applying: (text) => text.t('op.applyingInline'),
}

export interface InlineOperationProps extends Omit<OperationDialogProps, 'open' | 'onOpenChange'> {
  // onClose is Cancel or Close: the placing view starts over or removes it.
  onClose: () => void
  // onApplying says when an apply starts and ends running. The dialog blocks
  // closing then; the placing view must not remove this meanwhile.
  onApplying?: (applying: boolean) => void
}

// InlineOperation is OperationDialog's content as part of the page, for a
// view too small for a modal dialog.
export function InlineOperation(props: InlineOperationProps) {
  return <OperationContent surface={inlineSurface} {...props} />
}

// OperationDialog runs one changing command: inputs from its schema, the
// plan's preview, confirm or cancel, the apply's progress and the read-back.
// While a login waits for the person, closing it ends the login.
export function OperationDialog({ command, open, onOpenChange, onFinished, initial, ...look }: OperationDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && (
        <OperationContent
          surface={dialogSurface}
          command={command}
          initial={initial}
          onClose={() => onOpenChange(false)}
          onFinished={onFinished}
          {...look}
        />
      )}
    </Dialog>
  )
}

const stages = [
  { key: 'op.step.inputs', phases: ['inputs', 'planning', 'planFailed'] },
  { key: 'op.step.preview', phases: ['preview'] },
  { key: 'op.step.progress', phases: ['applying'] },
  { key: 'op.step.readBack', phases: ['finished'] },
] as const

function Stages({ phase, confirm }: { phase: Phase; confirm: boolean }) {
  const { t } = useCardText()
  // Without the preview stop, the preview step shows only when an apply was
  // refused and waits there.
  const shown = confirm || phase === 'preview' ? stages : stages.filter((s) => s.key !== 'op.step.preview')
  const at = shown.findIndex((s) => (s.phases as readonly Phase[]).includes(phase))
  return (
    <ol aria-label={t('op.steps')} className="flex flex-wrap items-center gap-x-1.5 gap-y-1 text-xs">
      {shown.map((s, i) => (
        <li key={s.key} className="flex items-center gap-1.5">
          <span
            aria-current={i === at ? 'step' : undefined}
            className={cn(
              'rounded-full border px-2 py-0.5',
              i === at ? 'border-primary bg-primary font-semibold text-primary-foreground' : 'border-border text-muted-foreground',
            )}
          >
            <span className="tabular-nums">{i + 1}.</span> {t(s.key)}
          </span>
          {i < shown.length - 1 && (
            <span aria-hidden="true" className="text-muted-foreground">
              ›
            </span>
          )}
        </li>
      ))}
    </ol>
  )
}

function Message({ tone, icon: I, slot, children, role }: { tone: Tone; icon: typeof CircleAlert; slot: string; children: ReactNode; role?: 'alert' | 'status' }) {
  return (
    <div role={role} data-slot={slot} className={cn('flex items-start gap-2 rounded-md px-3 py-2 text-sm', tones[tone])}>
      <I aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
      <div className="min-w-0 break-words">{children}</div>
    </div>
  )
}

function ErrorLine({ error }: { error: ApiError }) {
  return (
    <>
      <code className="font-semibold">{error.code}</code>: {error.message}
    </>
  )
}

const summaryLook: Record<Summary['kind'], [Tone, typeof CircleAlert]> = {
  confirmed: ['success', CircleCheck],
  notConfirmed: ['danger', CircleAlert],
  failed: ['danger', CircleAlert],
  unknown: ['warning', CircleHelp],
  ended: ['warning', CircleStop],
}

export const endedInDialog = 'you chose End login'

function OperationContent({
  surface,
  onApplying,
  command,
  initial,
  onClose,
  onFinished,
  title,
  intro,
  inputs,
  confirm: confirmOf = true,
  labels,
}: {
  surface: Surface
  onApplying?: (applying: boolean) => void
  command: Command
  initial?: Values
  onClose: () => void
  onFinished?: () => void
  title?: string
  intro?: ReactNode
  inputs?: FieldInputs
  confirm?: boolean | ((values: Values) => boolean)
  labels?: (values: Values) => ActionLabels
}) {
  const source = useDataSource()
  const text = useCardText()
  const { t } = text
  const fields = useMemo(() => fieldsOf(command), [command])
  const [values, setValues] = useState(() => initialValues(fields, initial))
  const confirm = typeof confirmOf === 'function' ? confirmOf(values) : confirmOf
  const label = labels?.(values) ?? {}
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [state, dispatch] = useReducer(runReducer, initialRun)
  const [logins, loginDispatch] = useReducer(loginReducer, [])
  // controller aborts the running plan's or apply's request, which cancels
  // it on the server; it is set only while a plan or an apply streams.
  const controller = useRef<AbortController | null>(null)
  // stored is the id of a plan the server holds that was not applied;
  // closing the dialog drops it.
  const stored = useRef<string | null>(null)
  const applied = useRef(false)
  const finished = useRef(onFinished)
  const body = useRef<HTMLDivElement>(null)

  const sourceRef = useRef(source)
  useEffect(() => {
    finished.current = onFinished
    sourceRef.current = source
  })

  useEffect(() => {
    return () => {
      // Closing while a plan streams, or while an apply streams during a
      // login wait, ends the request.
      controller.current?.abort()
      controller.current = null
      if (stored.current) void sourceRef.current.dropPlan(stored.current)
      stored.current = null
      if (applied.current) finished.current?.()
      applied.current = false
    }
  }, [])

  const applying = state.phase === 'applying'
  useEffect(() => {
    if (!applying || !onApplying) return
    onApplying(true)
    return () => onApplying(false)
  }, [applying, onApplying])

  // Each new phase moves focus to the dialog body, whose controls changed.
  useEffect(() => {
    if (state.phase !== 'inputs') body.current?.focus()
  }, [state.phase])

  const phase = state.phase
  const busy = phase === 'planning' || phase === 'applying'

  // now ticks once a second while planning, for the time so far; it is
  // only on screen.
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (phase !== 'planning') return
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [phase])

  const preview = async () => {
    const r = requestBody(fields, values)
    if (!r.ok) {
      setErrors(r.errors)
      return
    }
    setErrors({})
    const at = Date.now()
    setNow(at)
    dispatch({ type: 'plan', at })
    const ac = new AbortController()
    controller.current = ac
    const p = await source.plan<PlanBody>(
      command.api ?? '',
      r.body,
      (line) => {
        if (ac.signal.aborted) return
        if (line.event === 'checking' && typeof line.check === 'string') dispatch({ type: 'checking', check: line.check })
        else if (line.event === 'checked' && Array.isArray(line.steps)) dispatch({ type: 'checked', steps: line.steps as Step[] })
      },
      ac.signal,
    )
    if (controller.current === ac) controller.current = null
    // Cancel, Escape, close and unmount abort the plan: nothing is stored.
    const next = afterPlan(p, ac.signal.aborted)
    if (next.drop) void sourceRef.current.dropPlan(next.drop)
    if (next.store) stored.current = next.store
    if (next.action) dispatch(next.action)
    // Without the preview stop, a stored plan that asks no confirmation is
    // applied at once.
    const atOnce = applyAtOnce(confirm, next)
    if (atOnce) void apply(atOnce)
  }

  const apply = async (planId?: string) => {
    const id = planId ?? state.planId
    if (!id) return
    stored.current = null
    applied.current = true
    dispatch({ type: 'apply' })
    const ac = new AbortController()
    controller.current = ac
    const o = await source.apply<OpResult>(
      id,
      true,
      (line) => {
        if (line.event === 'progress' && line.progress) dispatch({ type: 'progress', event: line.progress as ProgressEvent })
        else if (line.event === 'login_step' && line.step) loginDispatch({ type: 'step', step: line.step as LoginStep, at: Date.now() })
      },
      ac.signal,
    )
    if (controller.current === ac) controller.current = null
    // An aborted apply already has its ending, or the dialog is gone.
    if (ac.signal.aborted) return
    // A refused apply leaves the plan stored, except when it is gone.
    if (!o.ok && o.status !== undefined && o.status !== 404) stored.current = id
    loginDispatch({ type: 'outcome', outcome: o })
    dispatch({ type: 'applied', outcome: o })
  }

  // endLogin aborts the apply while a login waits, for the reason given.
  const endLogin = (reason: string) => {
    const ac = controller.current
    if (!ac) return
    controller.current = null
    dispatch({ type: 'aborted', reason })
    loginDispatch({ type: 'ended', reason })
    ac.abort()
  }
  const endRef = useRef(endLogin)
  useEffect(() => {
    endRef.current = endLogin
  })

  // The timeout: one timer per running login, until 15 minutes after its
  // first step. A login that succeeded or failed, the outcome and unmount
  // clear it.
  const phaseNow = state.phase
  useEffect(() => {
    if (phaseNow !== 'applying') return
    const timers = logins
      .filter(running)
      .map((s) => setTimeout(() => endRef.current(timeoutReason), Math.max(0, endsAt(s) - Date.now())))
    return () => {
      for (const t of timers) clearTimeout(t)
    }
  }, [logins, phaseNow])

  const cancel = () => {
    // Cancel while planning stops the planning on the server.
    controller.current?.abort()
    controller.current = null
    if (stored.current) void source.dropPlan(stored.current)
    stored.current = null
    onClose()
  }

  const onChange = (key: string, v: FieldValue) => {
    setValues((prev) => ({ ...prev, [key]: v }))
    if (errors[key]) setErrors((prev) => Object.fromEntries(Object.entries(prev).filter(([k]) => k !== key)))
  }

  const sum = summary(state, text)
  const plan = state.plan
  const changing = plan ? changingCount(plan) : 0
  const needYou = plan ? blockedChanges(plan).length : 0
  const toApply = changing - needYou
  const kept = plan ? (plan.steps ?? []).length - changing : 0
  const unapplied = phase === 'finished' ? unconfirmedBlocked(state.rows) : []
  const refused = state.refused
  const canRetry = refused === undefined || refused.status === 409
  // A login waiting for the person may be ended by closing; any other
  // running apply keeps the dialog open.
  const loginWait = phase === 'applying' && waiting(logins)
  const locked = phase === 'applying' && !loginWait
  const panels =
    logins.length > 0 && (phase === 'applying' || phase === 'finished') ? (
      <div className="flex flex-col gap-3" data-slot="logins">
        {logins.map((s) => (
          <LoginPanel
            key={s.provider}
            state={s}
            planId={state.planId}
            onCodeSent={(p) => loginDispatch({ type: 'codeSent', provider: p })}
          />
        ))}
      </div>
    ) : null

  const { Content, Header, Title, Description, Footer } = surface

  return (
    <Content
      showCloseButton={!locked}
      onEscapeKeyDown={(e) => {
        if (locked) e.preventDefault()
      }}
      onInteractOutside={(e) => {
        if (phase === 'applying') e.preventDefault()
      }}
      data-phase={phase}
      className="flex max-h-[calc(100svh-2rem)] flex-col bg-card sm:max-w-2xl"
    >
      <Header>
        <Title>{title ?? command.path}</Title>
        <Description>{text.command(command, 'short')}</Description>
        {command.long && command.long !== command.short && (
          <details className="text-sm text-muted-foreground">
            <summary className="w-fit cursor-pointer rounded-sm text-foreground focus-visible:outline-3 focus-visible:outline-offset-2 focus-visible:outline-ring">
              {t('op.about')}
            </summary>
            <p className="mt-2 break-words whitespace-pre-line">{text.command(command, 'long')}</p>
          </details>
        )}
        <Stages phase={phase} confirm={confirm} />
      </Header>

      <div
        ref={body}
        tabIndex={-1}
        aria-busy={busy}
        className={surface.body}
      >
        {intro}
        {(phase === 'inputs' || phase === 'planning' || phase === 'planFailed') && (
          <form
            id="operation-form"
            noValidate
            onSubmit={(e) => {
              e.preventDefault()
              if (phase !== 'planning') void preview()
            }}
            // The footer button is not a submit button (a sandboxed frame blocks form
            // submission), so Enter in a field starts the preview explicitly.
            onKeyDown={(e) => {
              const t = e.target as HTMLElement
              if (e.key !== 'Enter' || e.defaultPrevented || e.nativeEvent.isComposing) return
              if (t.tagName !== 'INPUT' || (t as HTMLInputElement).type === 'checkbox') return
              e.preventDefault()
              if (phase !== 'planning') void preview()
            }}
            className="flex flex-col gap-4"
          >
            {phase === 'planFailed' && state.error && (
              <Message tone="danger" icon={CircleAlert} slot="plan-error" role="alert">
                <ErrorLine error={state.error} />
              </Message>
            )}
            <OperationFields
              fields={fields}
              values={values}
              errors={errors}
              disabled={phase === 'planning'}
              onChange={onChange}
              inputs={inputs}
            />
          </form>
        )}

        {phase === 'planning' && (
          <section aria-label={t('op.planning')} data-slot="planning" className="flex flex-col gap-3">
            <Message tone="info" icon={LoaderCircle} slot="planning-status">
              <span className="font-medium">{t('op.planningTitle')}</span>{' '}
              {text.node('op.planningElapsed', {
                seconds: (
                  <span data-slot="elapsed" className="tabular-nums">
                    {t('op.seconds', { count: elapsedSeconds(state.planStarted, now) })}
                  </span>
                ),
              })}
            </Message>
            <OperationItems rows={state.rows} phase={phase} label={t('op.itemsChecked')} checking={state.checking} />
          </section>
        )}

        {phase === 'preview' && plan && (
          <>
            {refused && (
              <Message tone="danger" icon={CircleAlert} slot="refused" role="alert">
                <ErrorLine error={refused.error} />
              </Message>
            )}
            <p data-slot="plan-count" className="text-sm">
              {text.node(toApply === 1 ? 'op.changes.one' : 'op.changes.other', { count: <span className="font-semibold tabular-nums">{toApply}</span> })}
              {needYou > 0 && (
                <span>, {text.node(needYou === 1 ? 'op.need.one' : 'op.need.other', { count: <span className="font-semibold tabular-nums">{needYou}</span> })}</span>
              )}
              {kept > 0 && <span className="text-muted-foreground">, {text.node('op.kept', { count: <span className="tabular-nums">{kept}</span> })}</span>}. {t('op.noApply')}
            </p>
            <OperationItems rows={state.rows} phase={phase} label={t('op.itemsPlanned')} />
            <Notes notes={plan.notes ?? []} />
          </>
        )}

        {phase === 'applying' && (
          <>
            <Message tone="info" icon={LoaderCircle} slot="applying" role="status">
              {loginWait
                ? 'Applying. Sign in below to continue.'
                : surface.applying(text)}
            </Message>
            {panels}
            {loginWait && (
              <p data-slot="end-login-note" className="text-sm break-words text-muted-foreground">
                Ending the login cancels this {command.path}; run it again to continue.
              </p>
            )}
            <OperationItems rows={state.rows} phase={phase} label={t('op.itemsApplying')} />
          </>
        )}

        {phase === 'finished' && sum && (
          <>
            <Message tone={summaryLook[sum.kind][0]} icon={summaryLook[sum.kind][1]} slot="summary" role="status">
              <span data-summary={sum.kind} className="font-medium">
                {state.ending === 'readOnly' && sum.kind === 'confirmed' ? t('summary.nothing', { text: sum.text }) : sum.text}
              </span>
            </Message>
            <BlockedMessage steps={unapplied} />
            {state.error && sum.kind !== 'unknown' && (
              <Message tone="danger" icon={CircleAlert} slot="final-error" role="alert">
                <ErrorLine error={state.error} />
              </Message>
            )}
            {state.error && sum.kind === 'unknown' && (
              <p data-slot="final-error" className="text-sm break-words text-muted-foreground">
                <ErrorLine error={state.error} />
              </p>
            )}
            {panels}
            <OperationItems rows={state.rows} phase={phase} label={t('op.itemsReadBack')} />
            <Notes notes={readBackNotes(state)} />
          </>
        )}
      </div>

      <Footer>
        {(phase === 'inputs' || phase === 'planning' || phase === 'planFailed') && (
          <>
            <Button variant="outline" onClick={cancel}>
              {t('op.cancel')}
            </Button>
            {/* A button, not a submit: a sandboxed frame without allow-forms (an
                MCP App) blocks form submission, so Enter in a field does nothing there. */}
            <Button type="button" onClick={() => void preview()} disabled={phase === 'planning'}>
              {phase === 'planning' && <LoaderCircle aria-hidden="true" className="motion-safe:animate-spin" />}
              {phase === 'planning' ? t('op.planningButton') : (label.submit ?? (confirm ? t('op.preview') : t('op.submit')))}
            </Button>
          </>
        )}
        {phase === 'preview' &&
          (canRetry ? (
            <>
              <Button variant="outline" onClick={cancel}>
                {t('op.cancel')}
              </Button>
              <Button onClick={() => void apply()}>{refused ? t('op.applyAgain') : (label.apply ?? t('op.apply'))}</Button>
            </>
          ) : (
            <Button variant="outline" onClick={cancel}>
              {t('op.close')}
            </Button>
          ))}
        {loginWait && (
          <Button variant="outline" onClick={() => endLogin(endedInDialog)} data-action="end-login">
            <CircleStop aria-hidden="true" />
            End login
          </Button>
        )}
        {phase === 'applying' && (
          <Button disabled>
            <LoaderCircle aria-hidden="true" className="motion-safe:animate-spin" />
            {t('op.applyingButton')}
          </Button>
        )}
        {phase === 'finished' && (
          <Button variant="outline" onClick={onClose}>
            {t('op.close')}
          </Button>
        )}
      </Footer>
    </Content>
  )
}
