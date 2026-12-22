import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { text } from '@/lib/testing'

import { IssueFlow } from './IssueFlow'

// The Home flow (#457): the six steps of the default delivery
// mode, with who acts at each and no CI or CD wait.
const html = renderToStaticMarkup(<IssueFlow />)
const items = [...html.match(/<ol class="sr-only">(.*)<\/ol>/)![1].matchAll(/<li>(.*?)<\/li>/g)].map((m) => text(m[1]))
const legend = [...html.matchAll(/<li[^>]*data-kind="([^"]+)"[^>]*>(.*?)<\/li>/g)].map((m) => ({ id: m[1], text: text(m[2]) }))

describe('IssueFlow', () => {
  it('is a diagram figure with its caption', () => {
    expect(html).toMatch(/^<figure[^>]*data-slot="diagram"/)
    expect(html).toContain('The six steps of one Issue')
    expect(html).toContain('pause')
    expect(html).toContain('pending')
  })

  it('lists the six steps in order with their sub-steps, labels and who acts', () => {
    expect(items).toEqual([
      'Issue: You, or the Scope stage for a request: scope or request label, then one Assignee. Labels: scope, request. Who acts: A person’s control point. Leads to Shape.',
      'Shape: Shape stage: Author, then Validator, then Shape published. Labels: shaped. Who acts: Agent work; Nibfin, no agent. Leads to Deliver.',
      'Deliver: Deliver stage: Writer, then Acceptor, then pull request. Who acts: Agent work; Nibfin, no agent. Leads to Review.',
      'Review: Review stage: the reviewer checks against the Shape. Who acts: Agent work. Leads to Merge.',
      'Merge: Part of the Review stage: merged into the base, after required reviews. Who acts: GitHub; A person’s control point. Leads to Delivered.',
      'Delivered: Nibfin, after the merge: delivered comment and label, then Issue closed, then downstream Issues woken. Labels: delivered. Who acts: Nibfin, no agent.',
    ])
  })

  it('names the stage or actor of every step and uses the legend’s role names', () => {
    const marks = ['You, or the Scope stage', 'Shape stage', 'Deliver stage', 'Review stage', 'Part of the Review stage', 'Nibfin, after the merge']
    items.forEach((item, i) => expect(item, `step ${i + 1}`).toContain(marks[i]))
    expect(items[2]).toContain('Acceptor')
    expect(items[2]).not.toContain('Accept,')
    const agent = legend.find((k) => k.id === 'agent')!.text
    for (const role of ['Author', 'Validator', 'Writer', 'Acceptor', 'reviewer']) expect(agent).toContain(role)
  })

  it('credits only Nibfin, without an agent, with labelling, closing and waking', () => {
    const delivered = items.at(-1)!
    expect(delivered).toContain('Who acts: Nibfin, no agent.')
    expect(delivered).not.toContain('GitHub')
    expect(delivered).not.toContain('Agent work')
  })

  it('explains the four kinds in the legend', () => {
    expect(legend.map((k) => k.id)).toEqual(['agent', 'github', 'nibfin', 'person'])
    const [agent, github, nibfin, person] = legend.map((k) => k.text)
    expect(agent).toContain('Shape Author and Validator')
    expect(agent).toContain('Writer and Acceptor')
    expect(agent).toContain('reviewer')
    expect(github).toContain('merge')
    expect(github).not.toMatch(/checks|\bCI\b|\bCD\b/)
    for (const word of ['clos', 'label', 'wake', 'delivered', 'shaped']) expect(github).not.toContain(word)
    for (const word of ['shaped', 'pull request', 'delivered', 'closes', 'wakes']) expect(nibfin).toContain(word)
    for (const word of ['scope', 'request', 'Assignee', 'pause', 'pending', 'required reviews']) expect(person).toContain(word)
  })
})
