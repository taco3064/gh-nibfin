import { isValidElement, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import type { OperationDialogProps } from '@/components/operation/operation-dialog'
import type { FieldInputs, FieldProps } from '@/components/operation/operation-fields'
import type { Command, Field } from '@/lib/operation'
import type { Repair, RepairOption, StatusIssue } from '@/lib/status'

// OperationDialog is outside this test: the stand-in records what the
// Repair button opens it with and renders nothing.
const dialogs = vi.hoisted(() => [] as unknown[])
vi.mock('@/components/operation', () => ({
  OperationDialog: (props: unknown) => {
    dialogs.push(props)
    return null
  },
}))

// The log dialog is outside this test: the stand-in renders its trigger and
// records the job and Issue it was given.
vi.mock('@/components/runner/job-log-dialog', () => ({
  JobLogDialog: ({ id, issue, title, trigger }: { id: string; issue: { repo: string; number: number }; title: string; trigger: ReactNode }) => (
    <span data-job={id} data-repo={issue.repo} data-number={issue.number} data-title={title}>
      {trigger}
    </span>
  ),
}))

// The dialog parts render their children inline, in place of the Portal that
// renders nothing on the server, so the advice body shows in the markup.
vi.mock('@/components/ui/dialog', () => {
  const part =
    (slot: string) =>
      ({ children }: { children?: ReactNode }) => <div data-part={slot}>{children}</div>
  return {
    Dialog: part('dialog'),
    DialogContent: part('content'),
    DialogDescription: part('description'),
    DialogFooter: part('footer'),
    DialogHeader: part('header'),
    DialogTitle: part('title'),
  }
})

import { RepairAction, RepairBadge, RepairSummary } from './repair-dialog'
import type { RepairTarget } from './use-repair-target'

const url = 'https://github.com/o/r/issues/7'

function issue(over: Partial<StatusIssue> = {}): StatusIssue {
  return {
    number: 7,
    title: 'Fix the thing',
    url,
    labels: ['pending'],
    pause: false,
    pending: true,
    createdAt: '2026-11-01T00:00:00Z',
    runs: [],
    ...over,
  }
}

function option(number: number, recommended = false): RepairOption {
  return { number, title: `Title ${number}`, consequence: `Consequence ${number}`, issueChange: number === 1 ? 'Adds a label' : '', recommended }
}

function repair(over: Partial<Repair> = {}): Repair {
  return { state: 'choose', reason: 'Two Shapes conflict', options: [option(1), option(2, true)], ...over }
}

const command: Command = { path: 'nibfin resume', api: 'resume', short: '', long: '', flags: null, args: null }
const ready: RepairTarget = { ready: true, command, recommended: 2 }
const enabled = { enabled: true } as const
const text = (html: string) => html.replaceAll('<!-- -->', '').replace(/<[^>]+>/g, '')

function field(key: string): Field {
  return { key, name: key, cli: `--${key}`, kind: 'text', help: '', required: true, allowed: [], multiple: false, initial: '' }
}

function props(key: string, value = '', values: Record<string, string> = {}): FieldProps {
  return { field: field(key), value, disabled: false, onChange: () => {}, values, set: () => {} }
}

function lastDialog(): OperationDialogProps {
  expect(dialogs).toHaveLength(1)
  return dialogs[0] as OperationDialogProps
}

function render(node: ReactNode): string {
  return renderToStaticMarkup(<>{node}</>)
}

beforeEach(() => {
  dialogs.length = 0
})

describe('RepairBadge', () => {
  it.each([
    ['repairing', 'Repairing'],
    ['choose', 'Waiting for your choice'],
    ['act', 'Needs your action'],
    ['other', 'Unknown repair state'],
  ])('shows %s with its label', (state, label) => {
    const html = render(<RepairBadge repair={repair({ state: state as Repair['state'] })} />)
    expect(html).toContain(`data-repair="${state === 'other' ? 'unknown' : state}"`)
    expect(text(html)).toContain(label)
  })
})

describe('RepairSummary', () => {
  it('shows the category, reason, what Nibfin did and the links', () => {
    const html = render(
      <RepairSummary
        issue={issue({ pendingComment: 'https://github.com/o/r/issues/7#c1' })}
        repair={repair({ category: 'Shape conflict', done: 'Retried once', record: 'https://github.com/o/r/issues/7#c2' })}
      />,
    )
    expect(html).toContain('data-slot="repair-category"')
    expect(text(html)).toContain('Shape conflict')
    expect(text(html)).toContain('Two Shapes conflict')
    expect(html).toContain('data-slot="repair-done"')
    expect(text(html)).toContain('Retried once')
    expect(html).toContain('href="https://github.com/o/r/issues/7#c2"')
    expect(text(html)).toContain('Repair record')
    expect(html).toContain('href="https://github.com/o/r/issues/7#c1"')
    expect(text(html)).toContain('Pending comment')
  })

  it('shows what an earlier decision left for a person', () => {
    const needsPerson = { comment: 'https://github.com/o/r/issues/7#c9', items: ['Add the <i>pause</i> label', 'Close the Issue'] }
    const html = render(<RepairSummary issue={issue({ needsPerson })} repair={repair()} />)
    expect(html).toContain('data-slot="needs-person"')
    expect(html.match(/data-slot="needs-person-item"/g)).toHaveLength(2)
    expect(text(html)).toContain('Needs a person: Nibfin did not do these')
    expect(html).not.toContain('<i>')
    expect(html).toContain('href="https://github.com/o/r/issues/7#c9"')
    expect(render(<RepairSummary issue={issue({ needsPerson: { comment: 'javascript:x', items: ['x'] } })} repair={repair()} />)).not.toContain('href="javascript:')
    expect(render(<RepairSummary issue={issue({ needsPerson: { comment: '', items: [] } })} repair={repair()} />)).not.toContain('needs-person')
  })

  it('leaves out what the record lacks', () => {
    const html = render(<RepairSummary issue={issue()} repair={repair()} />)
    expect(html).not.toContain('data-slot="repair-category"')
    expect(html).not.toContain('data-slot="repair-done"')
    expect(text(html)).toContain('No repair record')
    expect(text(html)).not.toContain('Pending comment')
  })

  it('shows an unsafe record link as text only', () => {
    const html = render(<RepairSummary issue={issue()} repair={repair({ record: 'javascript:alert(1)' })} />)
    expect(html).not.toContain('href="javascript:')
    expect(html).not.toContain('<a ')
    expect(text(html)).toContain('javascript:alert(1)')
  })

  it.each([
    [
      'a run',
      issue({ runs: [{ repo: 'o/r', name: 'n', workflow: 'w', status: 'completed', conclusion: 'success', createdAt: '2026-11-02T00:00:00Z', url: 'https://github.com/o/r/actions/runs/9' }] }),
      'Latest run',
    ],
    ['a read error', issue({ runs: undefined, runsError: { code: 'http_502', message: 'bad gateway' } }), 'Runs could not be read: http_502: bad gateway'],
    ['runs not read', issue({ runs: undefined }), 'Runs not read'],
    ['no runs', issue({ runs: [] }), 'No runs'],
  ])('shows the latest run area for %s', (_, i, label) => {
    const html = render(<RepairSummary issue={i} repair={repair()} />)
    expect(text(html)).toContain(label)
    if (label === 'Latest run') expect(html).toContain('href="https://github.com/o/r/actions/runs/9"')
  })
})

describe('the run record', () => {
  const job = '0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11'
  const opener = (html: string) => html.match(/<button[^>]*data-action="open-run-log"[^>]*>.*?<\/button>/)![0]

  it('opens the job log from a button named with the job id, not from a link', () => {
    const html = render(<RepairSummary issue={issue()} repair={repair({ job })} />)
    const b = opener(html)
    expect(text(b)).toBe(`Run log · job ${job}`)
    expect(b).not.toContain('href')
    expect(html).toContain(`data-job="${job}"`)
    expect(html).toContain('data-repo="github.com/o/r"')
    expect(html).toContain('data-number="7"')
    expect(html).toContain('data-title="Run record of #7"')
    expect(html).not.toContain('actions/runs')
    expect(text(html)).not.toContain('No run record named')
  })

  it('says no run record was named without a job id', () => {
    const html = render(<RepairSummary issue={issue()} repair={repair()} />)
    expect(html).not.toContain('open-run-log')
    expect(text(html)).toContain('No run record named')
  })

  it('is in the dialog of a choose Issue', () => {
    render(<RepairAction issue={issue()} repair={repair({ job })} gate={enabled} target={ready} onChanged={() => {}} />)
    expect(opener(render(lastDialog().intro))).toContain(job.slice(0, 8))
  })

  it('is in the dialog of an act Issue', () => {
    const html = render(
      <RepairAction issue={issue()} repair={repair({ state: 'act', options: undefined, job })} gate={enabled} target={{ ready: true }} onChanged={() => {}} />,
    )
    expect(text(opener(html))).toBe(`Run log · job ${job}`)
  })
})

describe('RepairAction for a choose record', () => {
  it('enables Repair and opens the resume command with the recommended option', () => {
    const i = issue()
    const r = repair()
    const html = render(<RepairAction issue={i} repair={r} gate={enabled} target={ready} describedBy="why" onChanged={() => {}} />)
    const button = html.match(/<button[^>]*data-action="repair"[^>]*>/)![0]
    expect(button).not.toMatch(/ disabled=""/)
    expect(button).not.toContain('aria-describedby')

    const d = lastDialog()
    expect(d.command).toBe(command)
    expect(d.title).toBe('Repair #7')
    expect(d.initial).toEqual({ issues: url, option: '2', reply: '' })
    // An option is sent at once; a reply stops at the preview.
    const confirm = d.confirm as (v: Record<string, string>) => boolean
    expect(confirm({ issues: url, option: '2', reply: '' })).toBe(false)
    expect(confirm({ issues: url, option: '', reply: 'Keep it' })).toBe(true)
    expect(d.labels?.({ option: '2', reply: '' })).toEqual({})
    expect(d.labels?.({ option: '', reply: 'Keep it' })).toEqual({ submit: 'Preview reply', apply: 'Send reply' })
    expect(isValidElement(d.intro)).toBe(true)
    expect(render(d.intro)).toContain('data-slot="repair-summary"')
  })

  it('shows the Issue as fixed text, the options as radios, and no repository field', () => {
    render(<RepairAction issue={issue()} repair={repair()} gate={enabled} target={ready} onChanged={() => {}} />)
    const inputs = lastDialog().inputs as FieldInputs

    const issues = render(inputs(props('issues', url)))
    expect(text(issues)).toContain('#7 Fix the thing')
    expect(issues).not.toContain('<input')

    const options = render(inputs(props('option', '2')))
    expect(options).toContain('role="radiogroup"')
    const radios = [...options.matchAll(/<button[^>]*role="radio"[^>]*>/g)].map((m) => m[0])
    expect(radios).toHaveLength(2)
    expect(radios[0]).toContain('value="1"')
    expect(radios[0]).toContain('aria-checked="false"')
    expect(radios[1]).toContain('value="2"')
    expect(radios[1]).toContain('aria-checked="true"')
    expect(text(options)).toContain('1.Title 1')
    expect(text(options)).toContain('Consequence 1')
    expect(text(options)).toContain('Suggested options')
    expect(text(options)).toContain('Nibfin changes the Issue: Adds a label')
    expect(text(options)).toContain('What happens nextConsequence 2')
    expect(text(options).match(/Nibfin changes the Issue/g)).toHaveLength(1)
    // Every card names what Nibfin may change and leaves the rest to the
    // person.
    expect(options.match(/data-slot="boundary"/g)).toHaveLength(2)
    expect(text(options).match(/Choosing this lets Nibfin change only the Issue text and Blocked by\./g)).toHaveLength(2)
    expect(text(options)).toContain('is yours to do')
    expect(options.match(/data-slot="recommended"/g)).toHaveLength(1)
    expect(options).toMatch(/data-option="2".*data-slot="recommended"/)
    expect(options).not.toMatch(/data-option="1"((?!data-option).)*data-slot="recommended"/)
    expect(options).not.toContain('<textarea')

    expect(inputs(props('repo'))).toBeNull()
    expect(inputs(props('other'))).toBeUndefined()
  })

  it('offers a reply in your own words beside the options', () => {
    render(<RepairAction issue={issue()} repair={repair()} gate={enabled} target={ready} onChanged={() => {}} />)
    const inputs = lastDialog().inputs as FieldInputs

    const empty = render(inputs(props('reply', '', { option: '2', reply: '' })))
    expect(empty).toContain('<textarea')
    expect(empty).toContain('data-replying="false"')
    expect(text(empty)).toContain('Reply in your own words')
    expect(text(empty)).toContain('Posted as written')

    const typed = render(inputs(props('reply', 'Keep <b>it</b>', { option: '', reply: 'Keep <b>it</b>' })))
    expect(typed).toContain('data-replying="true"')
    expect(text(typed)).toContain('sent instead of an option')
    // The reply is text, never markup.
    expect(typed).not.toContain('<b>')

    // While a reply is typed no card is checked.
    const options = render(inputs(props('option', '', { option: '', reply: 'Keep it' })))
    expect(options).not.toContain('aria-checked="true"')
  })

  it.each([
    ['the gate is disabled', { enabled: false, reason: 'Needs triage' } as const, ready],
    ['the target is not ready', enabled, { ready: false, reason: 'Reading the commands…' } as RepairTarget],
  ])('disables Repair when %s', (_, gate, target) => {
    const html = render(<RepairAction issue={issue()} repair={repair()} gate={gate} target={target} describedBy="why" onChanged={() => {}} />)
    const button = html.match(/<button[^>]*data-action="repair"[^>]*>/)![0]
    expect(button).toMatch(/ disabled=""/)
    expect(button).toContain('aria-describedby="why"')
    expect(dialogs).toHaveLength(target.ready ? 1 : 0)
  })
})

describe('RepairAction for a viewer without write permission', () => {
  it('enables Repair for a read-only dialog with the options and the reason, and no command', () => {
    const reason = 'Answering needs write permission on the repository.'
    const html = render(
      <RepairAction issue={issue()} repair={repair({ canAnswer: false })} gate={enabled} target={{ ready: false, reason, readOnly: true }} describedBy="why" onChanged={() => {}} />,
    )
    expect(html).not.toMatch(/data-action="repair"[^>]* disabled=""/)
    expect(html).toContain('aria-describedby="why"')
    expect(dialogs).toHaveLength(0)
    expect(html).toContain('data-slot="repair-summary"')
    expect(text(html)).toContain('Title 1')
    expect(text(html)).toContain('Title 2')
    expect(text(html)).toContain(reason)
    expect(html).not.toContain('type="radio"')
    expect(html).not.toContain('<textarea')
  })
})

describe('RepairAction for an act record', () => {
  const act = repair({
    state: 'act',
    options: undefined,
    advice: 'Rotate the token',
    steps: [
      { text: 'Open the settings', link: 'https://github.com/o/r/settings' },
      { text: 'Check the bad link', link: 'javascript:alert(1)' },
      { text: 'Run the command', command: 'gh nibfin resume 7' },
    ],
    bugReport: { url: 'https://github.com/taco3064/nibfin-core/issues/new', title: 'Bug title', body: 'Bug body' },
  })

  it('shows the advice, steps and bug report and runs nothing', () => {
    const html = render(<RepairAction issue={issue()} repair={act} gate={enabled} target={{ ready: true }} onChanged={() => {}} />)
    expect(dialogs).toHaveLength(0)
    const t = text(html)
    expect(t).toContain('Repair #7')
    expect(html).toContain('data-slot="repair-summary"')
    expect(html).toContain('data-slot="repair-advice"')
    expect(t).toContain('Rotate the token')
    expect(t).toContain('Open the settings')
    expect(t).toContain('Check the bad link')
    expect(t).toContain('Run the command')
    expect(html).toMatch(/<a href="https:\/\/github.com\/o\/r\/settings" target="_blank"/)
    expect(html).not.toContain('href="javascript:')
    expect(t).toContain('javascript:alert(1)')
    expect(html).toContain('<code>gh nibfin resume 7</code>')
    expect(html).toContain('aria-label="Copy the command of step 3"')
    expect(html).toContain('data-slot="repair-bug"')
    expect(html).toContain('href="https://github.com/taco3064/nibfin-core/issues/new"')
    expect(t).toContain('Bug title')
    expect(html).toContain('<code>Bug body</code>')
    expect(html).toContain('aria-label="Copy the bug report"')
    expect(html).toContain('data-slot="repair-resume-note"')
    expect(t).toContain('use Resume on the Issue to remove pending')
    expect(html).not.toContain('<form')
    expect(html).not.toContain('type="submit"')
    expect(html).not.toContain('<textarea')
  })

  it('leaves out the sections the record lacks', () => {
    const html = render(<RepairAction issue={issue()} repair={repair({ state: 'act', options: undefined })} gate={enabled} target={{ ready: true }} onChanged={() => {}} />)
    expect(dialogs).toHaveLength(0)
    expect(html).not.toContain('data-slot="repair-advice"')
    expect(html).not.toContain('data-slot="repair-steps"')
    expect(html).not.toContain('data-slot="repair-bug"')
    expect(html).not.toContain('data-action="copy"')
    expect(html).toContain('data-slot="repair-resume-note"')
  })
})
