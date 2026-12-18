import { describe, expect, it } from 'vitest'

import { description, examples, ROWS, sceneAt, stages, STATIC_STEP, type Scene } from './home-animation'

const frames: Scene[] = Array.from({ length: 200 }, (_, step) => sceneAt(step))
const last = stages.length - 1

describe('sceneAt', () => {
  it('moves each Issue forward one stage at a time, from Scope to Delivered', () => {
    const seen = new Map<number, number[]>()
    for (const { issues } of frames) {
      for (const i of issues) seen.set(i.number, [...(seen.get(i.number) ?? []), i.stage])
    }
    for (const [number, path] of seen) {
      for (let n = 1; n < path.length; n++) expect([0, 1], `#${number}`).toContain(path[n] - path[n - 1])
    }
    // An Issue that lived wholly inside the frames passed every stage.
    expect(new Set(seen.get(121))).toEqual(new Set([0, 1, 2, 3, 4]))
  })

  it('holds a blocked Issue in Scope until its blocker is delivered', () => {
    const delivered = new Set<number>()
    let blocked = 0
    for (const { issues } of frames) {
      for (const i of issues) if (i.stage === last) delivered.add(i.number)
      for (const i of issues) {
        if (i.blockedBy === null) continue
        blocked++
        expect(i.stage).toBe(0)
        expect(delivered.has(i.blockedBy)).toBe(false)
      }
      for (const i of issues) if (i.stage > 0 && i.number % 2 === 0) expect(delivered.has(i.number - 1)).toBe(true)
    }
    expect(blocked).toBeGreaterThan(0)
  })

  it('counts every delivery once and never goes down', () => {
    const delivered = new Set(frames[0].issues.filter((i) => i.stage === last).map((i) => i.number))
    let count = frames[0].delivered
    for (const scene of frames.slice(1)) {
      const fresh = scene.issues.filter((i) => i.stage === last && !delivered.has(i.number))
      for (const i of fresh) delivered.add(i.number)
      expect(scene.delivered).toBe(count + fresh.length)
      count = scene.delivered
    }
    expect(count).toBeGreaterThan(frames[0].delivered + 50)
  })

  it('always brings the next request while few Issues are active', () => {
    const requests = new Map<string, number>()
    frames.forEach(({ messages, issues }, step) => {
      for (const m of messages) {
        if (m.from !== 'you' || requests.has(m.id)) continue
        requests.set(m.id, step)
        if (step > 0) expect(issues.filter((i) => i.stage < last).length).toBeLessThanOrEqual(2)
      }
    })
    const starts = [...requests.values()]
    for (let n = 3; n < starts.length; n++) expect(starts[n] - starts[n - 1]).toBeLessThanOrEqual(5)
    expect(starts.length).toBeGreaterThan(30)
    for (const { issues } of frames) expect(issues.some((i) => i.stage < last)).toBe(true)
  })

  it('answers each request before its Issues open', () => {
    for (const { messages, issues } of frames) {
      for (const i of issues) {
        const exchange = Math.floor((i.number - 101) / 2)
        const stillShown = messages.some((m) => m.exchange === exchange)
        if (stillShown) expect(messages.some((m) => m.from === 'claude' && m.exchange === exchange)).toBe(true)
      }
    }
  })

  it('stays the same size and gives each Issue its own row', () => {
    for (const { messages, issues } of [...frames, sceneAt(1_000_000)]) {
      expect(messages.length).toBeLessThanOrEqual(4)
      expect(issues.length).toBeLessThanOrEqual(ROWS)
      expect(new Set(issues.map((i) => i.row)).size).toBe(issues.length)
      for (const i of issues) expect(i.row).toBeLessThan(ROWS)
    }
  })

  it('shows a whole story in the static frame', () => {
    const { messages, issues, delivered } = sceneAt(STATIC_STEP)
    expect(messages.at(-2)).toMatchObject({ from: 'you' })
    expect(messages.at(-1)).toMatchObject({ from: 'claude' })
    expect(issues.some((i) => i.blockedBy === null && i.stage < last)).toBe(true)
    expect(issues.some((i) => i.stage > 0 && i.stage < last)).toBe(true)
    expect(issues.some((i) => i.blockedBy !== null)).toBe(true)
    expect(issues.some((i) => i.stage === last)).toBe(true)
    expect(delivered).toBeGreaterThan(0)
  })

  it('describes the stages, the blocking and the next request in words', () => {
    const text = description.join(' ')
    for (const s of stages) expect(text).toContain(s)
    expect(text).toContain('Blocked by')
    expect(text).toContain(examples[1].request)
  })
})
