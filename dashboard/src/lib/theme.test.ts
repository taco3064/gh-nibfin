import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { parsePreference, readPreference, resolveTheme, storePreference, themeStorageKey } from './theme'

describe('resolveTheme', () => {
  it.each([
    ['dark', false, 'dark'],
    ['dark', true, 'dark'],
    ['light', false, 'light'],
    ['light', true, 'light'],
    ['system', false, 'dark'],
    ['system', true, 'light'],
  ] as const)('%s with prefersLight=%s is %s', (pref, prefersLight, want) => {
    expect(resolveTheme(pref, prefersLight)).toBe(want)
  })
})

describe('parsePreference', () => {
  it.each([
    ['dark', 'dark'],
    ['light', 'light'],
    ['system', 'system'],
    [null, 'dark'],
    ['', 'dark'],
    ['Light', 'dark'],
    ['auto', 'dark'],
  ] as const)('%j is %s', (stored, want) => {
    expect(parsePreference(stored)).toBe(want)
  })
})

describe('stored preference', () => {
  const stored = new Map<string, string>()
  const dataset: Record<string, string> = {}
  const listeners = new Set<() => void>()
  // theme.ts keeps the first media query list it gets, so one fake serves all tests.
  const media = {
    matches: false,
    addEventListener: (_: string, listener: () => void) => listeners.add(listener),
    removeEventListener: (_: string, listener: () => void) => listeners.delete(listener),
  }

  beforeEach(() => {
    stored.clear()
    media.matches = false
    vi.stubGlobal('window', { matchMedia: () => media })
    vi.stubGlobal('document', { documentElement: { dataset } })
    vi.stubGlobal('localStorage', {
      getItem: (key: string) => stored.get(key) ?? null,
      setItem: (key: string, value: string) => stored.set(key, value),
    })
  })
  afterEach(() => vi.unstubAllGlobals())

  it('persists an explicit choice and applies it', () => {
    storePreference('light')
    expect(stored.get(themeStorageKey)).toBe('light')
    expect(readPreference()).toBe('light')
    expect(dataset.theme).toBe('light')
  })

  it('follows the system only while System is chosen', () => {
    storePreference('system')
    expect(dataset.theme).toBe('dark')
    media.matches = true
    // A copy: the listener removes and re-adds itself while it runs.
    for (const listener of [...listeners]) listener()
    expect(dataset.theme).toBe('light')
    storePreference('dark')
    expect(listeners.size).toBe(0)
    expect(dataset.theme).toBe('dark')
  })

  it('still applies a choice when storage is unavailable', () => {
    const fail = () => {
      throw new Error('storage unavailable')
    }
    vi.stubGlobal('localStorage', { getItem: fail, setItem: fail })
    expect(readPreference()).toBe('dark')
    storePreference('light')
    expect(dataset.theme).toBe('light')
  })
})
