import { describe, expect, it } from 'vitest'

import { docsSources } from '@/app/llms/testing'

import { descriptionProblems } from './search-descriptions'

const page = (id: string, length: number, letter = 'a') => ({ id, description: letter.repeat(length) })

describe('descriptionProblems', () => {
  it('accepts different descriptions of 100 to 160 characters', () => {
    expect(descriptionProblems([page('a', 100), page('b', 160, 'b')])).toEqual([])
  })

  it('names every page with a problem and the reason', () => {
    expect(descriptionProblems([
      { id: 'none' },
      { id: 'blank', description: '   ' },
      page('short', 99),
      page('long', 161),
      page('one', 120),
      page('two', 120),
    ])).toEqual([
      'none: no description',
      'blank: no description',
      'short: the description has 99 characters, not 100 to 160',
      'long: the description has 161 characters, not 100 to 160',
      'one, two: the same description',
    ])
  })

  it('passes the docs pages as written', () => {
    expect(descriptionProblems(docsSources())).toEqual([])
  })
})
