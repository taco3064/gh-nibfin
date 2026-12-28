import { describe, expect, it, vi } from 'vitest'

import { oldAnchors, onRequest } from './old-anchors'

// The route middleware is the plain handler here, so it can be called directly.
vi.mock('@astrojs/starlight/route-data', () => ({ defineRouteMiddleware: (handler: unknown) => handler }))

interface HeadTag { tag: string; content: string }

// scriptFor runs the middleware for a page and returns the tags it adds.
function scriptFor(id: string): HeadTag[] {
  const head: HeadTag[] = []
  const handler = onRequest as unknown as (context: unknown) => void
  handler({ locals: { starlightRoute: { id, head } } })
  return head
}

// visit runs a page's forwarding script for a URL fragment, on a page that has
// the given element ids, and returns where it sends the visitor, if anywhere.
function visit(page: string, hash: string, ids: string[] = []): string | undefined {
  const replace = vi.fn<(url: string) => void>()
  const document = {
    getElementById: (id: string) => (ids.includes(id) ? {} : null),
    addEventListener: (_: string, listener: () => void) => listener(),
  }
  const run = new Function('document', 'location', 'addEventListener', scriptFor(page)[0]!.content) as (...args: unknown[]) => void
  run(document, { hash, replace }, () => {})
  return replace.mock.calls[0]?.[0]
}

describe('old anchor forwarding', () => {
  const base = import.meta.env.BASE_URL

  it('forwards a removed section to the fitting section of the same page', () => {
    const page = 'setup/repository-settings'
    expect(visit(page, '#moving-from-nibfinjson')).toBe(`${base}setup/repository-settings/#nibfinsettingsjson`)
    expect(visit(page, '#containerfile-support')).toBe(`${base}setup/repository-settings/#the-containerfile`)
  })

  it('forwards the removed connector sections from Setup and from Security itself', () => {
    const security = `${base}how-it-works/security/`
    for (const page of ['setup', 'how-it-works/security']) {
      expect(visit(page, '#limiting-connectors')).toBe(`${security}#what-a-job-loads`)
      expect(visit(page, '#what-keeps-or-removes-these-settings')).toBe(`${security}#the-claude-login-and-connectors`)
    }
  })

  it('forwards the setup steps of Get started that moved or changed number', () => {
    const start = `${base}quick-start/`
    for (const old of ['#1-install', '#3-add-a-station', '#4-log-in']) {
      expect(visit('quick-start', old)).toBe(`${start}#4-add-a-station`)
    }
    for (const old of ['#4-prepare-the-repository', '#5-prepare-the-repository']) {
      expect(visit('quick-start', old)).toBe(`${start}#3-prepare-the-repository`)
    }
    expect(visit('quick-start', '#2-install-the-nibfin-app', ['2-install-the-nibfin-app'])).toBeUndefined()
  })

  it('forwards a section that became a page without a fragment', () => {
    expect(visit('setup', '#stations')).toBe(`${base}setup/stations/`)
  })

  it('forwards the sections removed from Home under the base path', () => {
    expect(visit('', '#what-nibfin-guarantees')).toBe(`${base}#why-it-does-not-run-away`)
    expect(visit('', '#what-nibfin-is')).toBe(`${base}#three-steps`)
    expect(visit('', '#from-issue-to-merge')).toBe(`${base}how-it-works/`)
  })

  it('leaves an anchor that is on the page, an unknown one and a broken one', () => {
    expect(visit('setup', '#stations', ['stations'])).toBeUndefined()
    expect(visit('setup', '#unknown')).toBeUndefined()
    expect(visit('setup', '#%')).toBeUndefined()
    expect(visit('setup', '')).toBeUndefined()
  })

  it('adds no script to a page without old anchors', () => {
    expect(oldAnchors.faq).toBeUndefined()
    expect(scriptFor('faq')).toEqual([])
  })
})
