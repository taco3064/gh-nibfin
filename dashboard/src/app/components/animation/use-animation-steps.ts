import { useCallback, useEffect, useState, useSyncExternalStore, type RefObject } from 'react'

// The shared base of the website's animations: a step counter that runs only
// while the figure is in view, the reader has not paused it and the system does
// not ask for reduced motion.

export type AnimationState = 'playing' | 'paused' | 'offscreen' | 'static'

const reducedMotion = '(prefers-reduced-motion: reduce)'

export function watchReducedMotion(onChange: () => void) {
  const query = window.matchMedia(reducedMotion)
  query.addEventListener('change', onChange)
  return () => query.removeEventListener('change', onChange)
}

export const prefersReducedMotion = () => window.matchMedia(reducedMotion).matches

export function watchInView(element: Element, onChange: (inView: boolean) => void) {
  // Entries arrive oldest first; the last one is the current state.
  const observer = new IntersectionObserver((entries) => onChange(entries[entries.length - 1].isIntersecting))
  observer.observe(element)
  return () => observer.disconnect()
}

export function animationState(still: boolean, paused: boolean, inView: boolean): AnimationState {
  if (still) return 'static'
  if (paused) return 'paused'
  return inView ? 'playing' : 'offscreen'
}

/** Calls advance once per interval while playing; returns how to stop. */
export function runSteps(state: AnimationState, interval: number, advance: () => void) {
  if (state !== 'playing') return
  const timer = setInterval(advance, interval)
  return () => clearInterval(timer)
}

// The server and the first client render show the static frame.
const onServer = () => true

export function useAnimationSteps(figure: RefObject<HTMLElement | null>, interval: number, staticStep: number) {
  const still = useSyncExternalStore(watchReducedMotion, prefersReducedMotion, onServer)
  const [step, setStep] = useState(staticStep)
  const [paused, setPaused] = useState(false)
  const [inView, setInView] = useState(false)

  useEffect(() => {
    if (figure.current) return watchInView(figure.current, setInView)
  }, [figure])

  const state = animationState(still, paused, inView)

  useEffect(() => runSteps(state, interval, () => setStep((s) => s + 1)), [state, interval])

  const toggle = useCallback(() => setPaused((p) => !p), [])
  return { step: still ? staticStep : step, state, toggle }
}
