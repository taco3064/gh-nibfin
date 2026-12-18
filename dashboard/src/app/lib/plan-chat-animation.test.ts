import { describe, expect, it } from 'vitest'

import { description, plan, requests, sceneAt, STATIC_STEP, type PlanChatScene } from './plan-chat-animation'

const order: (keyof PlanChatScene)[] = ['statusRequest', 'statusCard', 'taskRequest', 'planCard', 'pressed', 'opened']
const shown = (step: number) => order.filter((part) => sceneAt(step)[part])
const loop = STATIC_STEP + 1

describe('sceneAt', () => {
  it('adds one part per step, in order, and keeps each', () => {
    for (let step = 0; step < order.length; step++) expect(shown(step)).toEqual(order.slice(0, step + 1))
  })

  it('holds the finished chat, then starts again without end', () => {
    for (let step = order.length; step < loop; step++) expect(shown(step)).toEqual(order)
    expect(loop).toBeGreaterThan(order.length + 1)
    for (const start of [loop, 1000 * loop]) {
      expect(shown(start)).toEqual(['statusRequest'])
      expect(shown(start + 1)).toEqual(['statusRequest', 'statusCard'])
    }
  })

  it('shows every part in the static step', () => {
    expect(shown(STATIC_STEP)).toEqual(order)
  })

  it('describes the requests and the blocking in words', () => {
    const text = description.join(' ')
    expect(text).toContain(requests.status)
    expect(text).toContain(requests.task)
    expect(text).toContain(`Blocked by #${plan[0].number}`)
  })
})
