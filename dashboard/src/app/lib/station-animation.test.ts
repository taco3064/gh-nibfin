import { describe, expect, it } from 'vitest'

import { caption, CONCURRENT_JOBS, description, STATIC_STEP, stationSceneAt, WAITING } from './station-animation'

const scenes = Array.from({ length: 60 }, (_, step) => stationSceneAt(step))
const numbers = (jobs: readonly ({ number: number } | null)[]) => jobs.flatMap((j) => (j ? [j.number] : []))

describe('stationSceneAt', () => {
  it('runs up to the concurrent job count, and reaches it', () => {
    for (const { places } of scenes) expect(places).toHaveLength(CONCURRENT_JOBS)
    const running = scenes.map(({ places }) => places.filter((p) => p?.state === 'running').length)
    expect(Math.max(...running)).toBe(CONCURRENT_JOBS)
  })

  it('leaves a finished place free for one step', () => {
    for (let row = 0; row < CONCURRENT_JOBS; row++) {
      const states = scenes.map(({ places }) => places[row]?.state ?? 'free').join(' ')
      expect(states).toContain('done free running')
      expect(states).not.toMatch(/free free|running free/)
    }
  })

  it('gives a free place to the first waiting Job', () => {
    let taken = 0
    for (let step = 1; step < scenes.length; step++) {
      const before = scenes[step - 1]
      scenes[step].places.forEach((now, row) => {
        if (!now || before.places[row]?.number === now.number) return
        expect(before.places[row], `step ${step}`).toBeNull()
        expect(now.number).toBe(before.waiting[0].number)
        expect(now.state).toBe('running')
        taken++
      })
    }
    expect(taken).toBeGreaterThan(10)
  })

  it('skips, repeats and moves back no Job', () => {
    const order = ['waiting', 'running', 'done', 'gone']
    const seen = new Map<number, number>()
    for (const { places, waiting } of scenes) {
      const now = new Map<number, number>(waiting.map((w) => [w.number, 0]))
      for (const p of places) if (p) now.set(p.number, order.indexOf(p.state))
      expect(now.size).toBe(waiting.length + numbers(places).length)
      for (const [number, at] of seen) if (!now.has(number)) now.set(number, at === 0 ? -1 : 3)
      for (const [number, at] of now) expect(at, `#${number}`).toBeGreaterThanOrEqual(seen.get(number) ?? 0)
      for (const [number, at] of now) seen.set(number, at)
    }
    const all = [...seen.keys()].sort((a, b) => a - b)
    expect(all).toEqual(all.map((_, i) => all[0] + i))
  })

  it('stays the same size at large steps', () => {
    for (const step of [1_000, 1_000_001]) {
      const { places, waiting } = stationSceneAt(step)
      expect(places).toHaveLength(CONCURRENT_JOBS)
      expect(waiting).toHaveLength(WAITING)
    }
  })

  it('shows waiting, running, done and free on the static frame', () => {
    const { places, waiting } = stationSceneAt(STATIC_STEP)
    expect(waiting).toHaveLength(WAITING)
    expect(places.map((p) => p?.state ?? 'free').sort()).toEqual(['done', 'free', 'running'])
  })

  it('says "station", never "slot"', () => {
    expect([caption, ...description].join(' ')).not.toMatch(/slot|pool|runner/i)
  })
})
