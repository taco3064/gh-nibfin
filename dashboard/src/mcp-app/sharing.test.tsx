import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { buildCardStrings } from '@/lib/card-strings'
import { cardText, CardTextContext, englishText } from '@/lib/card-text'
import type { WorkerJob } from '@/lib/status'
import { text } from '@/lib/testing'

import { cardData, type CardTool } from './cards'
import { jobWords } from './job-words'
import { StatusCard } from './status-card'

const full: WorkerJob = { repo: 'o/r', issue: 7, stage: 'deliver', state: 'queued', waiting: 'STATION_FULL', station: 'box' }
const station = (name: string, over: object = {}) => ({ name, online: true, sharesPlaces: true, jobLimit: 5, ...over })

function render(tool: CardTool, result: Record<string, unknown>, labels?: unknown) {
  const words = cardText(labels, buildCardStrings([]))
  const data = cardData(tool, result, {}, words)
  const html = renderToStaticMarkup(
    <CardTextContext value={words}>
      <StatusCard data={data} onOpen={() => {}} />
    </CardTextContext>,
  )
  return text(html)
}

const shared = 'Some of these places are shared with another account.'

describe('the words of a job waiting for a free place', () => {
  it('names the station, and leaves the name out when there is none or it is no text', () => {
    expect(jobWords(full, englishText)).toBe('Queued on box: waits for a free place on this station')
    for (const station of [undefined, '', 7 as unknown as string]) {
      expect(jobWords({ ...full, station }, englishText)).toBe('Queued: waits for a free place on this station')
    }
  })

  it('is listed on the stations card as queued', () => {
    const out = render('view_hosts', { queue: {}, jobs: [full] })
    expect(out).toContain('Queued on box: waits for a free place on this station')
    expect(out).not.toContain('Running on')
  })
})

describe('shared places on the status card', () => {
  const stations = { busy: 4, total: 5, sharesPlaces: true }

  it('says so under the numbers of each tool, without a limit for yourself and a repository', () => {
    const person = render('view_person', { repos: [], summary: { stations } })
    const repo = render('view_repo', { repo: 'o/r', issues: [], health: { worker: { queue: { shared: { busy: 4, total: 5 }, sharesPlaces: true } } } })
    for (const out of [person, repo]) {
      expect(out).toContain('4 of 5')
      expect(out).toContain(shared)
      expect(out).not.toContain('Job limit')
    }
  })

  it('names each online shared station of the stations card with its limit', () => {
    const out = render('view_hosts', {
      queue: { shared: { busy: 3, total: 4 }, sharesPlaces: true },
      hosts: [station('box'), station('bare', { jobLimit: undefined }), station('off', { online: false }), station('own', { sharesPlaces: false })],
    })
    expect(out).toContain(shared)
    expect(out).toContain('box: shared with another account. Job limit of the whole station: 5')
    expect(out).toContain('bare: shared with another account.')
    expect(out).not.toContain('off:')
    expect(out).not.toContain('own:')
  })

  it('lists five stations and counts the rest', () => {
    const out = render('view_hosts', { queue: {}, hosts: ['a', 'b', 'c', 'd', 'e', 'f', 'g'].map((n) => station(n)) })
    expect(out).toContain('e: shared')
    expect(out).not.toContain('f: shared')
    expect(out).toContain('2 more stations share their places.')
  })

  it.each([
    ['an earlier Worker', {}],
    ['places of its own', { sharesPlaces: false }],
    ['a value that is not true', { sharesPlaces: 'true' }],
  ])('says nothing for %s', (_, over) => {
    const out = render('view_hosts', { queue: { shared: { busy: 1, total: 4 }, ...over }, hosts: [station('box', { sharesPlaces: 1 })] })
    expect(out).not.toContain('shared with another account')
  })

  it('takes a translation, and English for one that leaves out a place', () => {
    const result = { queue: { shared: { busy: 1, total: 4 } }, hosts: [station('box')] }
    expect(render('view_hosts', result, { 'status.sharedStation': '{station}: geteilt, Grenze {limit}' })).toContain('box: geteilt, Grenze 5')
    expect(render('view_hosts', result, { 'status.sharedStation': 'geteilt {limit}' })).toContain('box: shared with another account.')
  })
})
