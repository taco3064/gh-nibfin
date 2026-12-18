import { describe, expect, it } from 'vitest'

import { verificationLine } from '@/app/components/VerificationLine'

import { description, sceneAt, stageNames, statusName, STATIC_STEP } from './verification-animation'

const loop = STATIC_STEP + 1
const steps = Array.from({ length: loop }, (_, step) => step)
// A round's stage states in stage order, or null before the round exists.
const round = (step: number, i: number) => {
  const found = sceneAt(step)[i]
  return found ? stageNames.map((name) => found.stages[name]).join(' ') : null
}

describe('sceneAt', () => {
  it('interrupts the first test as soon as the next commit merges', () => {
    expect(sceneAt(0)).toHaveLength(1)
    expect(round(0, 0)).toBe('running idle idle')
    expect(sceneAt(1)[0]).toMatchObject({ commit: 'A', merged: 'B', verified: false })
    expect(round(1, 0)).toBe('interrupted idle idle')
    expect(sceneAt(1)[1]).toMatchObject({ commit: 'B', waiting: true })
    expect(round(1, 1)).toBe('idle idle idle')
  })

  it('finishes the deployment after a merge and then skips e2e', () => {
    expect([2, 3, 4].map((step) => round(step, 1))).toEqual(['running idle idle', 'passed running idle', 'passed running idle'])
    expect(sceneAt(4)[1].merged).toBe('C')
    expect(sceneAt(4)[2]).toMatchObject({ commit: 'C', waiting: true })
    for (const step of steps.slice(5)) expect(round(step, 1)).toBe('passed passed skipped')
  })

  it('runs the last round in order and writes the status only after all passed', () => {
    expect([6, 7, 8, 9].map((step) => round(step, 2))).toEqual(['running idle idle', 'passed running idle', 'passed passed running', 'passed passed passed'])
    for (const step of steps) {
      for (const r of sceneAt(step)) {
        const states = stageNames.map((name) => r.stages[name])
        expect(r.verified).toBe(states.every((s) => s === 'passed'))
        // No stage starts before the one before it passes.
        states.slice(1).forEach((s, i) => {
          if (s === 'running' || s === 'passed') expect(states[i]).toBe('passed')
        })
      }
    }
    expect(steps.filter((step) => sceneAt(step).some((r) => r.verified))).toEqual(steps.slice(9))
  })

  it('shows the whole story in the static step, holds it and starts again', () => {
    expect([0, 1, 2].map((i) => round(STATIC_STEP, i))).toEqual(['interrupted idle idle', 'passed passed skipped', 'passed passed passed'])
    for (const step of steps.slice(10)) expect(sceneAt(step)).toEqual(sceneAt(9))
    for (const start of [loop, 1000 * loop]) expect(sceneAt(start)).toEqual(sceneAt(0))
  })

  it('names the stages and the status as the verification line diagram does', () => {
    expect(verificationLine.nodes.filter((n) => n.kinds?.includes('stage')).map((n) => n.id)).toEqual([...stageNames])
    expect(verificationLine.nodes.find((n) => n.id === 'verified')?.badges).toEqual([statusName])
  })

  it('describes the interruption, the skip and the pass in words', () => {
    const text = description.join(' ')
    for (const s of ['interrupted at once', 'e2e is skipped', 'during e2e', 'since the last verified commit', statusName]) expect(text).toContain(s)
  })
})
