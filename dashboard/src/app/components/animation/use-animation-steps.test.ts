import { afterEach, describe, expect, it, vi } from 'vitest'

import { animationState, prefersReducedMotion, runSteps, watchInView, watchReducedMotion } from './use-animation-steps'

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('animation base', () => {
  it('plays only in view, unpaused and with motion allowed', () => {
    expect(animationState(false, false, true)).toBe('playing')
    expect(animationState(false, false, false)).toBe('offscreen')
    expect(animationState(false, true, true)).toBe('paused')
    expect(animationState(false, true, false)).toBe('paused')
    expect(animationState(true, false, true)).toBe('static')
  })

  it('steps only while playing and stops its timer', () => {
    vi.useFakeTimers()
    const advance = vi.fn()
    for (const state of ['paused', 'offscreen', 'static'] as const) expect(runSteps(state, 100, advance)).toBeUndefined()
    const stop = runSteps('playing', 100, advance)!
    vi.advanceTimersByTime(250)
    expect(advance).toHaveBeenCalledTimes(2)
    stop()
    vi.advanceTimersByTime(500)
    expect(advance).toHaveBeenCalledTimes(2)
  })

  it('follows the figure in and out of view until it stops watching', () => {
    let report: (entries: { isIntersecting: boolean }[]) => void = () => {}
    const observe = vi.fn()
    const disconnect = vi.fn()
    vi.stubGlobal('IntersectionObserver', class {
      constructor(callback: typeof report) {
        report = callback
      }

      observe = observe
      disconnect = disconnect
    })
    const seen: boolean[] = []
    const element = {} as Element
    const stop = watchInView(element, (inView) => seen.push(inView))
    expect(observe).toHaveBeenCalledWith(element)
    report([{ isIntersecting: true }])
    report([{ isIntersecting: true }, { isIntersecting: false }])
    expect(seen).toEqual([true, false])
    stop()
    expect(disconnect).toHaveBeenCalled()
  })

  it('reads and follows the reduced-motion setting until it stops watching', () => {
    const query = { matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }
    const matchMedia = vi.fn(() => query)
    vi.stubGlobal('window', { matchMedia })
    expect(prefersReducedMotion()).toBe(true)
    expect(matchMedia).toHaveBeenCalledWith('(prefers-reduced-motion: reduce)')
    const onChange = vi.fn()
    const stop = watchReducedMotion(onChange)
    expect(query.addEventListener).toHaveBeenCalledWith('change', onChange)
    stop()
    expect(query.removeEventListener).toHaveBeenCalledWith('change', onChange)
  })
})
