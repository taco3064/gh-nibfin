import { describe, expect, it } from 'vitest'

import { staticStrings } from './card-strings'
import { cardText, englishText, stageWord, waitingWord } from './card-text'

describe('cardText', () => {
  it('shows English without labels, and for labels of any other shape', () => {
    for (const labels of [undefined, null, 'x', 5, true, [], ['app.refresh'], () => 'x']) {
      expect(cardText(labels).t('app.refresh')).toBe('Refresh')
    }
  })

  it('shows the translation of a key and English for the others', () => {
    const t = cardText({ 'app.refresh': 'Aktualisieren' })
    expect(t.t('app.refresh')).toBe('Aktualisieren')
    expect(t.t('app.back')).toBe('Back')
  })

  it('falls back to English for an empty value and a value that is not a string', () => {
    const t = cardText({ 'app.refresh': '', 'app.back': 3, 'app.reading': null, 'app.notListed': ['x'], 'badge.refreshOnly': {} })
    expect(t.t('app.refresh')).toBe('Refresh')
    expect(t.t('app.back')).toBe('Back')
    expect(t.t('app.reading')).toBe('Reading…')
    expect(t.t('app.notListed')).toBe(staticStrings['app.notListed'])
    expect(t.t('badge.refreshOnly')).toBe('Updates on Refresh')
  })

  it('shows a value that is only whitespace as given', () => {
    expect(cardText({ 'app.refresh': '  ' }).t('app.refresh')).toBe('  ')
  })

  it('reads only its own keys', () => {
    const labels = Object.create({ 'app.refresh': 'Inherited' }) as object
    expect(cardText(labels).t('app.refresh')).toBe('Refresh')
    expect(cardText(JSON.parse('{"__proto__":{"app.refresh":"X"}}')).t('app.refresh')).toBe('Refresh')
  })

  it('fills the places with the values and moves them as the translation says', () => {
    expect(cardText().t('status.needsCount', { count: 3 })).toBe('Needs you (3)')
    expect(cardText({ 'status.needsCount': '{count} Issues brauchen Sie' }).t('status.needsCount', { count: 3 })).toBe('3 Issues brauchen Sie')
    expect(cardText({ 'status.busyValue': '{total}/{busy} {busy}' }).t('status.busyValue', { busy: 1, total: 4 })).toBe('4/1 1')
  })

  it('shows English for a string whose translation leaves out a value from the data', () => {
    const t = cardText({ 'status.needsCount': 'Braucht Sie', 'status.busyValue': '{busy} belegt' })
    expect(t.t('status.needsCount', { count: 3 })).toBe('Needs you (3)')
    expect(t.t('status.busyValue', { busy: 1, total: 4 })).toBe('1 of 4')
  })

  it('leaves an unknown place of a translation as written', () => {
    expect(cardText({ 'app.refresh': 'Neu {laden}' }).t('app.refresh')).toBe('Neu {laden}')
  })

  it('inserts elements at the places of a translation', () => {
    const nodes = cardText({ 'fresh.from': 'Stand {time} Uhr' }).node('fresh.from', { time: 'T' }) as { props: { children: unknown } }[]
    expect(nodes.map((n) => n.props.children)).toEqual(['Stand ', 'T', ' Uhr'])
  })

  it('translates the text of a command only when the labels give it and the table has it', () => {
    const command = { api: 'resume', short: 'S', long: 'L' }
    const table = { ...staticStrings, 'command.resume.short': 'S', 'command.resume.long': 'L' }
    const t = cardText({ 'command.resume.short': 'Kurz', 'command.resume.long': '' }, table)
    expect(t.command(command, 'short')).toBe('Kurz')
    expect(t.command(command, 'long')).toBe('L')
    // Without the table's entry, as in the Dashboard, the command's own text stays.
    expect(cardText({ 'command.resume.short': 'Kurz' }).command(command, 'short')).toBe('S')
    expect(englishText.command({ short: 'Own' }, 'long')).toBe('Own')
  })

  it('names job stages and waiting codes, and shows an unknown one as received', () => {
    const t = cardText({ 'job.stage.deliver': 'Lieferung', 'wait.NO_HOST': 'wartet' })
    expect(stageWord(t, 'deliver')).toBe('Lieferung')
    expect(stageWord(t, 'verify')).toBe('verify')
    expect(stageWord(t, 'something_new')).toBe('something_new')
    expect(waitingWord(t, 'NO_HOST')).toBe('wartet')
    expect(waitingWord(t, 'LATER_CODE')).toBe('LATER_CODE')
  })

  it('gives English by default for the Dashboard', () => {
    expect(englishText.t('stage.shape')).toBe('Shape')
    expect(englishText.t('job.queuedFor', { reason: 'r' })).toBe('Queued: r')
  })
})
