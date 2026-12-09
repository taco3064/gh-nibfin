import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import type { Row, Step } from '@/lib/operation'

import { BlockedMessage, OperationItems } from './operation-items'

const blockedStep: Step = {
  id: 'app-permissions:42',
  action: 'add in the App settings',
  target: 'https://github.com/settings/apps/x/permissions',
  current: 'missing',
  next: 'present',
  noChange: false,
  afterStart: false,
  blocked: { code: 'app_permissions_missing', next: 'open the page, tick it, then run gh nibfin upgrade again' },
}

function row(over: Partial<Row> = {}): Row {
  return { id: blockedStep.id, action: blockedStep.action, target: blockedStep.target, step: blockedStep, progress: 'waiting', ...over }
}

describe('OperationItems with a blocked change', () => {
  it('marks the row Needs you with its code and next step', () => {
    const html = renderToStaticMarkup(<OperationItems rows={[row()]} phase="preview" label="Planned items" />)
    expect(html).toContain('data-badge="blocked"')
    expect(html).toContain('Needs you')
    expect(html).toContain('data-slot="item-blocked"')
    expect(html).toContain('app_permissions_missing')
    expect(html).toContain('then run gh nibfin upgrade again')
  })

  it('shows no Waiting tag for it while applying', () => {
    const html = renderToStaticMarkup(<OperationItems rows={[row()]} phase="applying" label="Planned items" />)
    expect(html).toContain('Needs you')
    expect(html).not.toContain('Waiting')
    expect(html).not.toContain('In progress')
  })

  it('leaves a row without the mark as it was', () => {
    const plain = { ...blockedStep, blocked: undefined }
    const html = renderToStaticMarkup(<OperationItems rows={[row({ step: plain })]} phase="applying" label="Planned items" />)
    expect(html).not.toContain('Needs you')
    expect(html).not.toContain('item-blocked')
    expect(html).toContain('Waiting')
  })
})

describe('BlockedMessage', () => {
  it('is an alert naming each change with its code and next step', () => {
    const html = renderToStaticMarkup(<BlockedMessage steps={[blockedStep]} />)
    expect(html).toContain('role="alert"')
    expect(html).toContain('data-slot="blocked"')
    expect(html).toContain('data-blocked="app-permissions:42"')
    expect(html).toContain('app_permissions_missing')
    expect(html).toContain('open the page, tick it')
  })

  it('renders nothing when no change is blocked', () => {
    expect(renderToStaticMarkup(<BlockedMessage steps={[]} />)).toBe('')
  })
})
