import { afterEach, describe, expect, it, vi } from 'vitest'

import { readChangelog } from './changelog-source'

const now = new Date('2026-12-18T00:00:00Z')
const token = 'secret-token'
const run = 'https://github.com/taco3064/nibfin-e2e/actions/runs/7'

const release = (tag: string, published: string | null, extra: object = {}) => ({
  tag_name: tag,
  html_url: `https://github.com/taco3064/gh-nibfin/releases/tag/${tag}`,
  draft: false,
  prerelease: false,
  published_at: published,
  body: null,
  ...extra,
})

const issue = (number: number, closedAt: string, extra: object = {}) => ({
  number,
  title: `Issue ${number}`,
  html_url: `https://github.com/taco3064/gh-nibfin/issues/${number}`,
  closed_at: closedAt,
  ...extra,
})

const json = (body: unknown, headers: Record<string, string> = {}) => new Response(JSON.stringify(body), { headers })

// github answers the two releases lists and the four Issue lists; override
// replaces the answer of one URL.
function github(override: (url: URL) => Response | undefined = () => undefined) {
  return vi.fn(async (input: string | URL | Request) => {
    const url = new URL(String(input))
    const replaced = override(url)
    if (replaced) return replaced
    if (url.pathname.endsWith('/gh-nibfin/releases')) {
      return json([
        release('v1', '2026-12-01T16:30:00Z', { body: `Verified: ${run}.` }),
        release('v3', null, { draft: true }),
        release('v2', '2026-12-10T00:00:00Z', { prerelease: true }),
      ])
    }
    if (url.pathname.endsWith('/gh-nibfin/issues')) {
      if (url.searchParams.has('page')) return json([issue(2, '2026-12-15T00:00:00Z'), issue(4, '2026-01-01T00:00:00Z')])
      return json([issue(1, '2026-12-16T00:00:00Z'), issue(3, '2026-12-16T00:00:00Z', { pull_request: {} })], {
        link: `<${url.href}&page=2>; rel="next", <${url.href}&page=2>; rel="last"`,
      })
    }
    return json([])
  })
}

afterEach(() => vi.restoreAllMocks())

describe('readChangelog', () => {
  it('reads every page, without drafts, pull requests or older Issues', async () => {
    const fetcher = github()
    const result = await readChangelog(token, now, fetcher)
    if (result.source !== 'github') throw new Error(result.source)
    expect(result.date).toBe('2026-12-18')
    expect(result.releases.map((r) => r.repo)).toEqual(['taco3064/gh-nibfin', 'taco3064/nibfin-core'])
    expect(result.releases[0].releases.map((r) => [r.version, r.date, r.prerelease, r.verification])).toEqual([
      ['v2', '2026-12-10', true, undefined],
      // Published after midnight in Taipei.
      ['v1', '2026-12-02', false, run],
    ])
    expect(result.weeks.flatMap((w) => w.repos.flatMap((r) => r.issues.map((i) => i.number)))).toEqual([1, 2])
    expect(fetcher).toHaveBeenCalledTimes(7)
    for (const [url, init] of fetcher.mock.calls as unknown as [string, RequestInit][]) {
      expect(url.startsWith('https://api.github.com/repos/taco3064/')).toBe(true)
      expect(init.redirect).toBe('error')
      expect(new Headers(init.headers).get('authorization')).toBe(`Bearer ${token}`)
    }
    const first = new URL(String(fetcher.mock.calls.map(([u]) => String(u)).find((u) => u.includes('/issues?'))))
    expect(Object.fromEntries(first.searchParams)).toEqual({ labels: 'delivered', state: 'closed', since: '2026-10-25T16:00:00.000Z', per_page: '100' })
  })

  const issues = (response: () => Response) => (url: URL) => (url.pathname.endsWith('/nibfin-e2e/issues') ? response() : undefined)

  it.each([
    ['a bad status', issues(() => new Response('no', { status: 403 })), 'HTTP 403'],
    ['an unexpected response', issues(() => json({ message: 'no' })), 'unexpected response'],
    ['a link elsewhere', issues(() => json([issue(1, '2026-12-16T00:00:00Z', { html_url: 'https://example.com/1' })])), 'unexpected response'],
    ['a next page elsewhere', issues(() => json([], { link: '<https://example.com/x>; rel="next"' })), 'https://example.com', '/x'],
    [
      'a network error that quotes the token',
      issues(() => {
        throw new TypeError(`"Bearer ${token}" is an invalid header value`)
      }),
      'invalid header value',
    ],
    [
      'the time limit',
      issues(() => {
        throw new DOMException('The operation was aborted due to timeout', 'TimeoutError')
      }),
      'TimeoutError',
    ],
  ])('gives unavailable on %s, with one warning without the token', async (_, override, cause, path = '/nibfin-e2e/issues') => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const fetcher = github(override)
    expect(await readChangelog(token, now, fetcher)).toEqual({ source: 'unavailable' })
    expect(warn).toHaveBeenCalledTimes(1)
    expect(warn.mock.calls[0][0]).toContain(cause)
    expect(warn.mock.calls[0][0]).toContain(path)
    expect(warn.mock.calls[0][0]).not.toContain(token)
    expect(fetcher.mock.calls.every(([u]) => String(u).startsWith('https://api.github.com/'))).toBe(true)
  })

  it('puts one time limit on the whole read', async () => {
    const timeout = vi.spyOn(AbortSignal, 'timeout')
    const fetcher = github()
    await readChangelog(token, now, fetcher)
    expect(timeout.mock.calls).toEqual([[60_000]])
    const signals = (fetcher.mock.calls as unknown as [string, RequestInit][]).map(([, init]) => init.signal)
    expect(new Set(signals).size).toBe(1)
  })
})
