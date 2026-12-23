import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

import { issueOfTitle } from './build'
import { createGitHub } from './github'
import { check, minInterval, missingWorkflowInterval } from './poller'
import { createdQuery, deliveredQuery, failureTotalQuery, formerAppTotals, initialState, loadedState, readApps, repos, specCandidatesQuery, websiteCandidatesQuery, codeqlCandidatesQuery, dependencyCandidatesQuery, languageCandidatesQuery, type Apps, type State } from './state'
import type { OwnerReader } from './owner'
import { FakeGitHub, apps, failuresPath, issueJSON, issuesPath, requestJSON, runJSON, runsPath, searchPathOf, specPath, codeqlPath, dependencyPath, languagePath, stuckPath, token, trendDateOf, websitePath, quick } from './testing'

const core = 'taco3064/nibfin-core'
const cli = 'taco3064/gh-nibfin'
const plugin = 'taco3064/nibfin-plugin'
const t0 = Date.parse('2026-11-25T00:00:00Z')
// The 7 Taipei days that end on 25 Nov, the Taipei date of t0, without a delivery.
const noDays = ['19', '20', '21', '22', '23', '24', '25'].map((d) => ({ date: `2026-11-${d}`, delivered: 0 }))

// ownerOK is an Owner's Worker with two hosts, one online, and one busy slot.
const ownerOK: OwnerReader = async () => ({
  ok: true,
  runners: { online: 1, total: 2, slots: [{ provider: 'claude', total: 2, busy: 1 }], queued: 3, running: 1 },
})

async function run(fake: FakeGitHub, state: State, now: number, budget?: number, owner: OwnerReader = ownerOK, names: Apps | null = apps) {
  fake.reset()
  return check(state, createGitHub({ token, fetch: fake.fetch, budget, ...quick }), now, owner, names)
}

async function first(fake: FakeGitHub) {
  return run(fake, initialState(), t0)
}

function issuesOf(state: State, repo: string) {
  return state.data?.repos.find((r) => r.repo === `github.com/${repo}`)?.issues ?? []
}

// withFormer is the counts shown for these live results: each with the former
// App's fixed total added.
const withFormer = (failures: number, duplicates: number) => ({ failures: failures + formerAppTotals.completed, duplicates: duplicates + formerAppTotals.notPlanned })
const formerOnly = withFormer(0, 0)

describe('issueOfTitle', () => {
  it('read run titles as status does', () => {
    expect(issueOfTitle('Nibfin · Taco3064/GH-Nibfin#12 · deliver')).toBe('taco3064/gh-nibfin#12')
    expect(issueOfTitle('Nibfin · taco3064/gh-nibfin@nibfin/issue-354 · route')).toBe('')
    expect(issueOfTitle('Nibfin · taco3064/gh-nibfin#012 · shape')).toBe('')
    expect(issueOfTitle('CI')).toBe('')
  })
})

describe('check', () => {
  it('reads everything on the first check', async () => {
    const fake = new FakeGitHub()
    fake.set(issuesPath(cli), [issueJSON(1, { labels: [{ name: 'Pause' }, { name: 'scope' }] }), issueJSON(2, { pull_request: {} })])
    const { state, changed, errors } = await first(fake)
    expect(errors).toEqual([])
    expect(changed).toBe(true)
    expect(state.seq).toBe(1)
    expect(state.at).toBe(t0)
    expect(state.okAt).toBe(t0)
    const gets = fake.gets()
    for (const repo of repos) {
      expect(gets).toContain(issuesPath(repo))
      expect(gets).toContain(runsPath(repo, 'nibfin-issue.yml'))
      expect(gets).toContain(runsPath(repo, 'nibfin-shared-runner.yml'))
    }
    expect(fake.graphqlCalls()).toHaveLength(1)
    const is = issuesOf(state, cli)
    expect(is).toHaveLength(1)
    expect(is[0]).toMatchObject({ number: 1, labels: ['Pause', 'scope'], pause: true, pending: false, blockedBy: [], runs: [] })
    expect(state.data?.summary).toEqual({ since: '2026-11-21T00:00:00+08:00', created: 50, delivered: 42, ...formerOnly, stuck: 0, days: noDays })
  })

  it('makes no follow-up and reports no change when every probe answers 304', async () => {
    const fake = new FakeGitHub()
    fake.set(issuesPath(cli), [issueJSON(1)])
    const one = await first(fake)
    const two = await run(fake, one.state, t0 + minInterval)
    expect(two.changed).toBe(false)
    expect(two.errors).toEqual([])
    expect(fake.graphqlCalls()).toHaveLength(0)
    const etagged = fake.requests.filter((r) => r.headers['If-None-Match'])
    // Every conditional read sent its ETag; only the 9 searches (2 totals
    // and 7 trend days), whose answers carried none, send none.
    expect(fake.requests.length - etagged.length).toBe(9)
    expect(two.state.seq).toBe(1)
    expect(two.state.okAt).toBe(t0 + minInterval)
  })

  it('reads the Issues and the blockers again after an open-Issues 200', async () => {
    const fake = new FakeGitHub()
    fake.set(issuesPath(cli), [issueJSON(1)])
    const one = await first(fake)
    fake.set(issuesPath(cli), [issueJSON(1), issueJSON(3)])
    fake.blockers['taco3064/gh-nibfin#3'] = [{ repo: core, number: 9, title: 'Core', state: 'OPEN', url: 'https://github.com/taco3064/nibfin-core/issues/9' }]
    const two = await run(fake, one.state, t0 + minInterval)
    expect(two.changed).toBe(true)
    expect(fake.graphqlCalls()).toHaveLength(1)
    expect(issuesOf(two.state, cli).map((i) => i.number)).toEqual([1, 3])
    expect(issuesOf(two.state, cli)[1].blockedBy).toEqual([{ repo: core, number: 9, title: 'Core', state: 'OPEN', url: 'https://github.com/taco3064/nibfin-core/issues/9' }])
  })

  it('counts a page count change as a change', async () => {
    const fake = new FakeGitHub()
    fake.set(issuesPath(cli), Array.from({ length: 100 }, (_, i) => issueJSON(i + 1)), 'W/"p1"')
    fake.set(issuesPath(cli, 2), [issueJSON(101)], 'W/"p2"')
    const one = await first(fake)
    expect(issuesOf(one.state, cli)).toHaveLength(101)
    expect(one.state.repos[cli].issues.etags).toEqual(['W/"p1"', 'W/"p2"'])
    // The first page now holds 99 Issues under the same ETag: a fake
    // inconsistency that only the page count can show.
    fake.routes.set(issuesPath(cli), { status: 200, body: Array.from({ length: 99 }, (_, i) => issueJSON(i + 1)), etag: 'W/"p1b"' })
    const two = await run(fake, one.state, t0 + minInterval)
    expect(two.changed).toBe(true)
    expect(two.state.repos[cli].issues.result?.pages).toHaveLength(1)
    expect(fake.gets()).not.toContain(issuesPath(cli, 2))
  })

  it('attaches runs by title and marks a full page that ends after the Issue was created', async () => {
    const fake = new FakeGitHub()
    fake.set(issuesPath(cli), [issueJSON(5, { created_at: '2026-11-22T00:00:00Z' }), issueJSON(6, { created_at: '2026-11-24T12:00:00Z' })])
    fake.set(runsPath(core, 'nibfin-shared-runner.yml'), {
      workflow_runs: [
        runJSON('Nibfin · Taco3064/GH-Nibfin#5 · shape', '2026-11-23T00:00:00Z'),
        runJSON('Nibfin · taco3064/gh-nibfin#5 · deliver', '2026-11-24T00:00:00Z'),
        runJSON('Nibfin · taco3064/gh-nibfin@nibfin/issue-5 · route', '2026-11-24T01:00:00Z'),
        runJSON('Nibfin · taco3064/nibfin-core#5 · deliver', '2026-11-24T02:00:00Z'),
        runJSON('CI', '2026-11-24T03:00:00Z'),
        ...Array.from({ length: 95 }, (_, i) => runJSON(`Nibfin · taco3064/nibfin-core#${100 + i} · shape`, '2026-11-23T06:00:00Z')),
      ],
    })
    const { state } = await first(fake)
    const [five, six] = issuesOf(state, cli)
    expect(five.runs?.map((r) => r.name)).toEqual(['Nibfin · taco3064/gh-nibfin#5 · deliver', 'Nibfin · Taco3064/GH-Nibfin#5 · shape'])
    expect(five.runs?.[0]).toEqual({ repo: core, name: 'Nibfin · taco3064/gh-nibfin#5 · deliver', workflow: 'Nibfin shared runner', status: 'completed', conclusion: 'success', createdAt: '2026-11-24T00:00:00Z', url: expect.any(String) })
    // The page's oldest run (11-23) is newer than #5 (11-22): older runs
    // may exist. #6 was created after it, so its runs are complete.
    expect(five.runsTruncated).toBe(true)
    expect(six.runsTruncated).toBeUndefined()
    expect(six.runs).toEqual([])
  })

  it('treats a missing workflow as no runs and no error, probed again after ten minutes', async () => {
    const fake = new FakeGitHub()
    fake.routes.delete(runsPath(cli, 'nibfin-shared-runner.yml'))
    fake.set(issuesPath(cli), [issueJSON(1)])
    const one = await first(fake)
    expect(one.errors).toEqual([])
    expect(issuesOf(one.state, cli)[0].runsError).toBeUndefined()
    expect(one.state.repos[cli].runs['nibfin-shared-runner.yml'].due).toBe(t0 + missingWorkflowInterval)
    await run(fake, one.state, t0 + minInterval)
    expect(fake.gets()).not.toContain(runsPath(cli, 'nibfin-shared-runner.yml'))
  })

  it('shows no runs and no error for a repository with neither polled workflow', async () => {
    const fake = new FakeGitHub()
    for (const wf of ['nibfin-issue.yml', 'nibfin-shared-runner.yml'] as const) fake.routes.delete(runsPath(plugin, wf))
    fake.set(issuesPath(plugin), [issueJSON(1)])
    const one = await first(fake)
    expect(one.errors).toEqual([])
    const [issue] = issuesOf(one.state, plugin)
    expect(issue.runsError).toBeUndefined()
    expect(issue.runs ?? []).toEqual([])
    for (const wf of ['nibfin-issue.yml', 'nibfin-shared-runner.yml'] as const) {
      expect(one.state.repos[plugin].runs[wf].due).toBe(t0 + missingWorkflowInterval)
    }
  })

  it('adds the entry of a repository missing from a stored state', async () => {
    const stored = initialState()
    delete stored.repos[plugin]
    const loaded = loadedState(JSON.parse(JSON.stringify(stored)) as State)
    expect(Object.keys(loaded.repos).sort()).toEqual([...repos].sort())
    const res = await run(new FakeGitHub(), loaded, t0)
    expect(res.errors).toEqual([])
    expect(res.state.data?.repos.map((r) => r.repo)).toEqual(repos.map((r) => `github.com/${r}`))
  })

  it('delays only the probe that sent x-poll-interval, and a failed probe until Retry-After', async () => {
    const fake = new FakeGitHub()
    fake.set(runsPath(cli, 'nibfin-issue.yml'), { workflow_runs: [] }, 'W/"r"', { 'x-poll-interval': '120' })
    fake.fail(issuesPath(core), 403, 'secondary rate limit', { 'retry-after': '90' })
    const one = await first(fake)
    expect(one.errors.map((e) => e.message)).toEqual([`GET ${issuesPath(core)}: HTTP 403: secondary rate limit`])
    expect(one.state.repos[cli].runs['nibfin-issue.yml'].due).toBe(t0 + 120_000)
    expect(one.state.repos[core].issues.due).toBe(t0 + 90_000)
    await run(fake, one.state, t0 + minInterval)
    expect(fake.gets()).not.toContain(runsPath(cli, 'nibfin-issue.yml'))
    expect(fake.gets()).not.toContain(issuesPath(core))
    expect(fake.gets()).toContain(runsPath(core, 'nibfin-issue.yml'))
    await run(fake, one.state, t0 + 120_000)
    expect(fake.gets()).toContain(runsPath(cli, 'nibfin-issue.yml'))
    expect(fake.gets()).toContain(issuesPath(core))
  })

  it('keeps the previous result and ETag on a failure and retries on the next check', async () => {
    const fake = new FakeGitHub()
    fake.set(issuesPath(cli), [issueJSON(1)], 'W/"good"')
    const one = await first(fake)
    fake.fail(issuesPath(cli), 502, 'Server Error')
    const two = await run(fake, one.state, t0 + minInterval)
    expect(two.changed).toBe(false)
    expect(two.errors).toEqual([{ code: 'github_api_failed', message: `GET ${issuesPath(cli)}: HTTP 502: Server Error` }])
    expect(two.state.repos[cli].issues.etags).toEqual(['W/"good"'])
    expect(issuesOf(two.state, cli).map((i) => i.number)).toEqual([1])
    expect(two.state.okAt).toBe(t0)
    fake.set(issuesPath(cli), [issueJSON(1)], 'W/"good"')
    const three = await run(fake, two.state, t0 + 2 * minInterval)
    expect(fake.gets()).toContain(issuesPath(cli))
    expect(three.errors).toEqual([])
    expect(three.state.okAt).toBe(t0 + 2 * minInterval)
  })

  it('keeps old ETags past the request budget and reads them on the next check', async () => {
    const fake = new FakeGitHub()
    const one = await first(fake)
    for (const repo of repos) fake.set(issuesPath(repo), [issueJSON(4)])
    const two = await run(fake, one.state, t0 + minInterval, 5)
    expect(fake.requests).toHaveLength(5)
    expect(two.errors.some((e) => e.message.includes('request budget of this check reached'))).toBe(true)
    // The issues read in budget wait for their blockers, so they are not
    // committed either.
    expect(two.state.repos[core].issues.etags).toEqual(one.state.repos[core].issues.etags)
    const three = await run(fake, two.state, t0 + 2 * minInterval)
    expect(three.errors).toEqual([])
    for (const repo of repos) expect(issuesOf(three.state, repo).map((i) => i.number)).toEqual([4])
  })

  it('sets blockedByError from a GraphQL error path and retries it', async () => {
    const fake = new FakeGitHub()
    fake.set(issuesPath(cli), [issueJSON(1), issueJSON(2)])
    fake.graphqlErrors = [{ message: 'Something went wrong', path: ['r0', 'i1', 'blockedBy'] }]
    const one = await first(fake)
    const [a, b] = issuesOf(one.state, cli)
    expect(a.blockedByError).toBeUndefined()
    expect(b.blockedByError).toEqual({ code: 'github_api_failed', message: `read the blockers of ${cli}#2: Something went wrong` })
    fake.graphqlErrors = []
    const two = await run(fake, one.state, t0 + minInterval)
    expect(fake.graphqlCalls()).toHaveLength(1)
    expect(issuesOf(two.state, cli)[1].blockedByError).toBeUndefined()
    expect(two.changed).toBe(true)
  })

  it('keeps the old blockers and Issues when the blocker query fails', async () => {
    const fake = new FakeGitHub()
    fake.set(issuesPath(cli), [issueJSON(1)])
    const one = await first(fake)
    fake.set(issuesPath(cli), [issueJSON(1), issueJSON(2)])
    fake.graphqlStatus = 502
    const two = await run(fake, one.state, t0 + minInterval)
    expect(two.errors[0].message).toContain('POST graphql: HTTP 502')
    expect(issuesOf(two.state, cli).map((i) => i.number)).toEqual([1])
    fake.graphqlStatus = 200
    const three = await run(fake, two.state, t0 + 2 * minInterval)
    expect(issuesOf(three.state, cli).map((i) => i.number)).toEqual([1, 2])
    expect(three.errors).toEqual([])
  })

  it('retries a failed blocker query after the lists answer 304 again and clears the error', async () => {
    const fake = new FakeGitHub()
    fake.set(issuesPath(cli), [issueJSON(1)], 'W/"l1"')
    const one = await first(fake)
    fake.set(issuesPath(cli), [issueJSON(1), issueJSON(2)], 'W/"l2"')
    fake.graphqlStatus = 502
    const two = await run(fake, one.state, t0 + minInterval)
    expect(two.errors[0].message).toContain('POST graphql: HTTP 502')
    expect(two.state.okAt).toBe(t0)
    // Issue 2 was closed again: the list is back to its old ETag (304).
    fake.set(issuesPath(cli), [issueJSON(1)], 'W/"l1"')
    fake.graphqlStatus = 200
    fake.blockers['taco3064/gh-nibfin#1'] = [{ repo: core, number: 9, title: 'Core', state: 'CLOSED', url: 'https://github.com/taco3064/nibfin-core/issues/9' }]
    const three = await run(fake, two.state, t0 + 2 * minInterval)
    expect(fake.requests.find((r) => r.path === issuesPath(cli))?.headers['If-None-Match']).toBe('W/"l1"')
    expect(fake.graphqlCalls()).toHaveLength(1)
    expect(three.errors).toEqual([])
    expect(three.state.blockers.lastError).toBeNull()
    expect(three.state.okAt).toBe(t0 + 2 * minInterval)
    expect(issuesOf(three.state, cli)[0].blockedBy).toHaveLength(1)
  })

  it('sets issuesError while the open Issues were never read', async () => {
    const fake = new FakeGitHub()
    fake.fail(issuesPath(cli), 404, 'Not Found')
    const { state } = await first(fake)
    const repo = state.data?.repos.find((r) => r.repo === `github.com/${cli}`)
    expect(repo).toEqual({ repo: `github.com/${cli}`, issues: [], issuesError: { code: 'github_api_failed', message: `GET ${issuesPath(cli)}: HTTP 404: Not Found` } })
  })

  it('makes no request and reports auth_unavailable without a token', async () => {
    const fake = new FakeGitHub()
    const res = await check(initialState(), createGitHub({ token: '', fetch: fake.fetch, ...quick }), t0, ownerOK, apps)
    expect(fake.requests).toHaveLength(0)
    expect(res.errors).toEqual([{ code: 'auth_unavailable', message: 'the Worker has no GITHUB_TOKEN secret' }])
    // The Owner's Worker needs no token: its counts are still read.
    expect(res.state.data?.runners).toMatchObject({ online: 1, total: 2 })
  })

  describe('Summary', () => {
    const created = 'repo:taco3064/nibfin-core repo:taco3064/gh-nibfin repo:taco3064/nibfin-e2e repo:taco3064/nibfin-plugin is:issue created:>=2026-11-21T00:00:00+08:00'
    const delivered = 'repo:taco3064/nibfin-core repo:taco3064/gh-nibfin repo:taco3064/nibfin-e2e repo:taco3064/nibfin-plugin is:issue is:closed label:delivered closed:>=2026-11-21T00:00:00+08:00'

    it('sends the created and delivered queries first, the delivered one without created:', async () => {
      const fake = new FakeGitHub()
      await first(fake)
      const qs = fake
        .gets()
        .filter((p) => p.startsWith('search/issues?per_page=1&') && trendDateOf(p) === null)
        .map((p) => new URLSearchParams(p.slice('search/issues?'.length)).get('q'))
      expect(qs.slice(0, 2)).toEqual([created, delivered])
      expect(qs[1]).not.toContain('created:')
    })

    it('takes each count from its answer total_count', async () => {
      const fake = new FakeGitHub()
      fake.set(searchPathOf(created), { total_count: 7, items: [] }, null)
      fake.set(searchPathOf(delivered), { total_count: 3, items: [] }, null)
      const { state } = await first(fake)
      expect(state.data?.summary).toEqual({ since: '2026-11-21T00:00:00+08:00', created: 7, delivered: 3, ...formerOnly, stuck: 0, days: noDays })
    })

    it('keeps the previous counts on a failure, and is null before the first success', async () => {
      const fake = new FakeGitHub()
      fake.fail(searchPathOf(delivered), 403, 'search rate limit')
      const one = await first(fake)
      expect(one.state.data?.summary).toMatchObject({ created: 50, delivered: null, error: { code: 'github_api_failed' } })
      fake.set(searchPathOf(delivered), { total_count: 42 }, null)
      const two = await run(fake, one.state, t0 + minInterval)
      expect(two.state.data?.summary).toEqual({ since: '2026-11-21T00:00:00+08:00', created: 50, delivered: 42, ...formerOnly, stuck: 0, days: noDays })
      fake.fail(searchPathOf(created), 500, 'boom')
      const three = await run(fake, two.state, t0 + 2 * minInterval)
      expect(three.state.data?.summary).toMatchObject({ created: 50, delivered: 42, error: { message: expect.stringContaining('HTTP 500') } })
    })

    it('is null with an error before any success', async () => {
      const fake = new FakeGitHub()
      fake.fail(searchPathOf(created), 403, 'x')
      fake.fail(searchPathOf(delivered), 403, 'x')
      const { state } = await first(fake)
      expect(state.data?.summary).toMatchObject({ created: null, delivered: null, error: { code: 'github_api_failed' } })
    })
  })
})

describe("the Owner's Worker", () => {
  it('serves its counts and reads no GitHub runner or job', async () => {
    const fake = new FakeGitHub()
    const { state, errors } = await first(fake)
    expect(errors).toEqual([])
    expect(state.data?.runners).toEqual({ online: 1, total: 2, slots: [{ provider: 'claude', total: 2, busy: 1 }], queued: 3, running: 1 })
    expect(fake.gets().some((p) => p.includes('/actions/runners') || p.includes('/jobs') || p.includes('status=in_progress'))).toBe(false)
  })

  it('keeps the last counts with the error of a failed read, without a GitHub error', async () => {
    const fake = new FakeGitHub()
    const one = await first(fake)
    const down: OwnerReader = async () => ({ ok: false, error: { code: 'worker_error', message: 'GET u/live: HTTP 503' } })
    const two = await run(fake, one.state, t0 + minInterval, undefined, down)
    expect(two.errors).toEqual([])
    expect(two.changed).toBe(true)
    expect(two.state.data?.runners).toMatchObject({ online: 1, error: { code: 'worker_error' } })
    const three = await run(fake, two.state, t0 + 2 * minInterval)
    expect(three.state.data?.runners.error).toBeUndefined()
  })

  it('keeps the last job details on a failed read and drops them once the Worker reports none', async () => {
    const jobs = [{ provider: 'claude', repo: 'acme/core', issue: 7, title: 'One', stage: 'deliver' }]
    const detailed = (list: typeof jobs): OwnerReader => async () => ({ ok: true, runners: { online: 1, total: 1, slots: [{ provider: 'claude', total: 1, busy: 1 }], queued: 0, running: 1, jobs: list } })
    const fake = new FakeGitHub()
    const one = await run(fake, initialState(), t0, undefined, detailed(jobs))
    expect(one.state.data?.runners.jobs).toEqual(jobs)
    const same = await run(fake, one.state, t0 + minInterval, undefined, detailed(structuredClone(jobs)))
    expect(same.changed).toBe(false)
    const moved = await run(fake, same.state, t0 + 2 * minInterval, undefined, detailed([{ ...jobs[0], stage: 'review' }]))
    expect(moved.changed).toBe(true)
    const down: OwnerReader = async () => ({ ok: false, error: { code: 'worker_error', message: 'GET u/live: HTTP 503' } })
    const failed = await run(fake, moved.state, t0 + 3 * minInterval, undefined, down)
    expect(failed.state.data?.runners).toMatchObject({ jobs: [{ stage: 'review' }], error: { code: 'worker_error' } })
    // ownerOK reports no details, as a Worker with them turned off does.
    const off = await run(fake, failed.state, t0 + 4 * minInterval)
    expect(off.state.owner.result).not.toHaveProperty('jobs')
    expect(off.state.data?.runners).not.toHaveProperty('jobs')
  })

  it('reports zero counts with the error before a good read', async () => {
    const fake = new FakeGitHub()
    const missing: OwnerReader = async () => ({ ok: false, error: { code: 'config_missing', message: 'NIBFIN_WORKER_URL is not set' } })
    const { state } = await run(fake, initialState(), t0, undefined, missing)
    expect(state.data?.runners).toEqual({ online: 0, total: 0, slots: [], queued: 0, running: 0, error: { code: 'config_missing', message: 'NIBFIN_WORKER_URL is not set' } })
  })
})

describe('delivered trend', () => {
  const trend = (state: State) => state.data?.summary.days
  const dayQ = (date: string) => `repo:taco3064/nibfin-core repo:taco3064/gh-nibfin repo:taco3064/nibfin-e2e repo:taco3064/nibfin-plugin is:issue is:closed label:delivered closed:${date}T00:00:00+08:00..${date}T23:59:59+08:00`
  const dates = (from: number, to = from + 6) => Array.from({ length: to - from + 1 }, (_, i) => `2026-11-${String(from + i).padStart(2, '0')}`)
  const etagsOf = (ds: string[]) => Object.fromEntries(ds.map((d) => [d, `W/"${d}"`]))
  const ifNoneMatch = (fake: FakeGitHub) => fake.requests.filter((r) => trendDateOf(r.path) !== null).map((r) => r.headers['If-None-Match'] ?? null)

  it('counts each of the 7 Taipei days that end today with one count-only search, oldest first', async () => {
    const fake = new FakeGitHub()
    fake.trend.counts = { '2026-11-19': 1, '2026-11-20': 2, '2026-11-21': 1, '2026-11-25': 1, '2026-11-18': 9, '2026-11-26': 9 }
    const { state, errors } = await first(fake)
    expect(errors).toEqual([])
    expect(fake.trendQueries()).toEqual(dates(19).map(dayQ))
    for (const p of fake.gets().filter((x) => trendDateOf(x) !== null)) expect(p).toMatch(/^search\/issues\?per_page=1&q=/)
    expect(trend(state)).toEqual([
      { date: '2026-11-19', delivered: 1 },
      { date: '2026-11-20', delivered: 2 },
      { date: '2026-11-21', delivered: 1 },
      { date: '2026-11-22', delivered: 0 },
      { date: '2026-11-23', delivered: 0 },
      { date: '2026-11-24', delivered: 0 },
      { date: '2026-11-25', delivered: 1 },
    ])
    // The stored result and the built data hold counts only.
    expect(Object.keys(state.search.trend.result ?? {})).toEqual(['start', 'days'])
    expect(JSON.stringify(state.data?.summary)).not.toContain('issues/')
  })

  it('ends a check with 302 delivered Issues in 7 days and summary totals above 300 without an error', async () => {
    const fake = new FakeGitHub()
    fake.set(searchPathOf(createdQuery), { total_count: 402, incomplete_results: false, items: [] }, null)
    fake.set(searchPathOf(deliveredQuery), { total_count: 330, incomplete_results: false, items: [] }, null)
    fake.trend.counts = { '2026-11-19': 40, '2026-11-20': 41, '2026-11-21': 42, '2026-11-22': 43, '2026-11-23': 44, '2026-11-24': 45, '2026-11-25': 47 }
    const { state, errors } = await first(fake)
    expect(errors).toEqual([])
    expect(fake.trendQueries()).toHaveLength(7)
    expect(trend(state)?.reduce((n, d) => n + d.delivered, 0)).toBe(302)
    expect(trend(state)?.map((d) => d.delivered)).toEqual([40, 41, 42, 43, 44, 45, 47])
    expect(state.data?.summary).toEqual({ since: '2026-11-21T00:00:00+08:00', created: 402, delivered: 330, ...formerOnly, stuck: 0, days: trend(state) })
    // The cost of the trend is 7 requests, whatever the counts are.
    fake.trend.counts['2026-11-25'] = 5047
    const two = await run(fake, state, t0 + minInterval)
    expect(two.errors).toEqual([])
    expect(fake.trendQueries()).toHaveLength(7)
    expect(trend(two.state)?.at(-1)).toEqual({ date: '2026-11-25', delivered: 5047 })
  })

  it('puts the count of 27 Nov last when it is 27 Nov in Taipei', async () => {
    const fake = new FakeGitHub()
    fake.trend.counts = { '2026-11-27': 1 }
    const now = Date.parse('2026-11-26T16:30:00Z') // 00:30 on 27 Nov in Taipei
    const { state } = await run(fake, initialState(), now)
    const days = trend(state) ?? []
    expect(days.map((d) => d.date)).toEqual(dates(21))
    expect(days.map((d) => d.delivered)).toEqual([0, 0, 0, 0, 0, 0, 1])
  })

  it('sends the stored ETag of each date and keeps the counts of dates that answer 304', async () => {
    const fake = new FakeGitHub()
    fake.trend = { counts: { '2026-11-23': 1, '2026-11-25': 2 }, etags: etagsOf(dates(19)) }
    const one = await first(fake)
    expect(ifNoneMatch(fake)).toEqual(Array(7).fill(null))
    expect(one.state.search.trend.etags).toEqual(dates(19).map((d) => `W/"${d}"`))
    const two = await run(fake, one.state, t0 + minInterval)
    expect(ifNoneMatch(fake)).toEqual(dates(19).map((d) => `W/"${d}"`))
    expect(two.changed).toBe(false)
    expect(two.errors).toEqual([])
    expect(two.state.search.trend.result).toEqual(one.state.search.trend.result)
    expect(trend(two.state)?.map((d) => d.delivered)).toEqual([0, 0, 0, 0, 1, 0, 2])

    // Today changes: only that date answers 200, the others keep their 304.
    fake.trend.counts['2026-11-25'] = 3
    fake.trend.etags = { ...fake.trend.etags, '2026-11-25': 'W/"25b"' }
    const three = await run(fake, two.state, t0 + 2 * minInterval)
    expect(three.errors).toEqual([])
    expect(three.changed).toBe(true)
    expect(trend(three.state)?.map((d) => d.delivered)).toEqual([0, 0, 0, 0, 1, 0, 3])
    expect(three.state.search.trend.etags.at(-1)).toBe('W/"25b"')
  })

  it('reads the new 7 days at the first check after Taipei midnight, reusing the ETags of the 6 dates that remain', async () => {
    const fake = new FakeGitHub()
    fake.trend = { counts: { '2026-11-23': 1 }, etags: etagsOf(dates(19, 26)) }
    const late = Date.parse('2026-11-25T15:59:50Z') // 23:59:50 on 25 Nov in Taipei
    const one = await run(fake, initialState(), late)
    expect(trend(one.state)?.at(-1)?.date).toBe('2026-11-25')
    // 10 s before the probe would be due again; the same day reads nothing.
    await run(fake, one.state, late + 5_000)
    expect(fake.trendQueries()).toEqual([])
    const two = await run(fake, one.state, late + 20_000)
    expect(fake.trendQueries()).toEqual(dates(20).map(dayQ))
    expect(ifNoneMatch(fake)).toEqual([...dates(20, 25).map((d) => `W/"${d}"`), null])
    expect(two.errors).toEqual([])
    expect(trend(two.state)?.map((d) => d.date)).toEqual(dates(20))
    expect(trend(two.state)?.map((d) => d.delivered)).toEqual([0, 0, 0, 1, 0, 0, 0])
    expect(two.state.search.trend.etags).toEqual(dates(20).map((d) => `W/"${d}"`))
  })

  it('fails on incomplete results or a missing total_count, naming the date', async () => {
    const fake = new FakeGitHub()
    fake.trend.incomplete = ['2026-11-23']
    const one = await first(fake)
    expect(one.errors.map((e) => e.message)).toEqual(['read the delivered trend: GitHub reported incomplete results for 2026-11-23'])
    expect(trend(one.state)).toBeUndefined()

    const other = new FakeGitHub()
    other.set(searchPathOf(dayQ('2026-11-24')), { items: [] }, null)
    const two = await first(other)
    expect(two.errors.map((e) => e.message)).toEqual(['read the delivered trend: no total_count for 2026-11-24'])
    expect(trend(two.state)).toBeUndefined()
  })

  it('keeps the stored result and ETags on a failed date, leaves days out and recovers on the next check', async () => {
    const fake = new FakeGitHub()
    fake.trend = { counts: { '2026-11-23': 1 }, etags: etagsOf(dates(19)) }
    const one = await first(fake)
    expect(trend(one.state)?.[4]).toEqual({ date: '2026-11-23', delivered: 1 })
    fake.trend.counts['2026-11-24'] = 150
    fake.trend.etags = { ...fake.trend.etags, '2026-11-24': 'W/"24b"' }
    fake.trend.fail = { '2026-11-25': 502 }
    const two = await run(fake, one.state, t0 + minInterval)
    expect(two.errors).toHaveLength(1)
    expect(two.errors[0].message).toContain('HTTP 502')
    expect(two.state.search.trend.result).toEqual(one.state.search.trend.result)
    expect(two.state.search.trend.etags).toEqual(one.state.search.trend.etags)
    expect(two.state.data?.summary.days).toBeUndefined()
    expect(two.state.data?.summary).toMatchObject({ created: 50, delivered: 42, error: { message: expect.stringContaining('HTTP 502') } })
    fake.trend.fail = undefined
    const three = await run(fake, two.state, t0 + 2 * minInterval)
    expect(three.errors).toEqual([])
    expect(trend(three.state)?.[5]).toEqual({ date: '2026-11-24', delivered: 150 })
    expect(three.state.data?.summary.error).toBeUndefined()
  })

  it('names the count error before the trend error', async () => {
    const fake = new FakeGitHub()
    fake.fail(searchPathOf(createdQuery), 403, 'rate limit')
    fake.trend.incomplete = ['2026-11-19']
    const { state } = await first(fake)
    expect(state.data?.summary.error?.message).toContain('HTTP 403: rate limit')
  })

  it('reads the trend last: a spent budget holds back only the trend, read on the next check', async () => {
    const fake = new FakeGitHub()
    fake.set(issuesPath(cli), [issueJSON(1)])
    fake.trend.counts = { '2026-11-23': 1 }
    // 4 × (issues, 2 workflows), 2 searches and 1 blocker query.
    const one = await run(fake, initialState(), t0, 15)
    expect(fake.requests).toHaveLength(15)
    expect(fake.trendQueries()).toEqual([])
    // The trend and the self-found and stuck counts are all held back.
    expect(one.errors).toHaveLength(3)
    expect(one.errors.every((e) => e.message.includes('request budget of this check reached'))).toBe(true)
    expect(one.state.data?.summary).toMatchObject({ created: 50, delivered: 42, failures: null, duplicates: null, stuck: null, error: { message: expect.stringContaining('request budget of this check reached') } })
    expect(one.state.data?.summary.days).toBeUndefined()
    expect(issuesOf(one.state, cli).map((i) => i.number)).toEqual([1])
    expect(one.state.blockers.lastError).toBeNull()

    // A budget spent part way through the trend fails the trend as a whole.
    const mid = await run(fake, initialState(), t0, 18)
    expect(fake.trendQueries()).toHaveLength(3)
    expect(mid.errors).toHaveLength(3)
    expect(mid.errors.every((e) => e.message.includes('request budget of this check reached'))).toBe(true)
    expect(mid.state.search.trend.result).toBeNull()

    const two = await run(fake, one.state, t0 + minInterval)
    expect(fake.trendQueries()).toEqual(dates(19).map(dayQ))
    expect(two.errors).toEqual([])
    expect(trend(two.state)?.[4].delivered).toBe(1)
    expect(two.state.data?.summary).toMatchObject({ ...formerOnly, stuck: 0 })
  })
})

describe('self-found failures and stuck', () => {
  it('counts exactly the fixed totals of the former App when the live searches are empty', async () => {
    const { state, errors } = await first(new FakeGitHub())
    expect(errors).toEqual([])
    expect(state.data?.summary).toMatchObject({ failures: 8, duplicates: 5 })
  })

  const plus = 'nibfin-plus[bot]'
  const app = 'nibfin[bot]'
  const slow = 60_000

  function setCounts(fake: FakeGitHub, completed: number, notPlanned: number, stuck = 0) {
    fake.set(failuresPath('completed'), { total_count: completed, items: [] }, null)
    fake.set(failuresPath('not-planned'), { total_count: notPlanned, items: [] }, null)
    fake.set(stuckPath, { total_count: stuck, items: [] }, null)
  }

  function summary(state: State) {
    return state.data?.summary
  }

  it('asks the exact queries over the four repositories and the start date', () => {
    const q = failureTotalQuery(apps, 'completed')
    for (const repo of repos) expect(q).toContain(`repo:${repo}`)
    expect(q.match(/author:\S+/g)).toEqual(['author:app/nibfin', 'author:app/nibfin-plus'])
    expect(q).toContain('author:app/nibfin author:app/nibfin-plus label:request is:closed reason:completed closed:>=2026-11-21T00:00:00+08:00')
    expect(failureTotalQuery(apps, 'not-planned')).toContain('reason:not-planned')
  })

  it('asks for and matches the configured App names', async () => {
    const other: Apps = { nibfin: 'other', plus: 'other-plus' }
    expect(failureTotalQuery(other, 'completed').match(/author:\S+/g)).toEqual(['author:app/other', 'author:app/other-plus'])
    for (const q of [specCandidatesQuery(other), websiteCandidatesQuery(other), codeqlCandidatesQuery(other), dependencyCandidatesQuery(other), languageCandidatesQuery(other)]) expect(q.match(/author:\S+/g)).toEqual(['author:app/other-plus'])

    const fake = new FakeGitHub()
    const total = { total_count: 10, items: [] }
    fake.set(searchPathOf(failureTotalQuery(other, 'completed')), total, null)
    fake.set(searchPathOf(failureTotalQuery(other, 'not-planned')), total, null)
    fake.set(searchPathOf(specCandidatesQuery(other), 100, 1), { total_count: 2, items: [requestJSON('other-plus[bot]', 'Spec updated', 'completed'), requestJSON(plus, 'Spec updated', 'completed')] }, null)
    fake.set(searchPathOf(websiteCandidatesQuery(other), 100, 1), { total_count: 0, items: [] }, null)
    for (const q of [codeqlCandidatesQuery(other), dependencyCandidatesQuery(other), languageCandidatesQuery(other)]) fake.set(searchPathOf(q, 100, 1), { total_count: 0, items: [] }, null)
    const { state, errors } = await run(fake, initialState(), t0, undefined, ownerOK, other)
    expect(errors).toEqual([])
    expect(summary(state)).toMatchObject(withFormer(9, 10))
  })

  it('fails the read and keeps the stored counts when the App names are missing', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 8, 3)
    const one = await first(fake)
    const two = await run(fake, one.state, t0 + slow, undefined, ownerOK, null)
    expect(two.errors).toEqual([{ code: 'github_api_failed', message: 'read the self-found failures: the App names are not configured' }])
    expect(two.state.search.selfFound.result).toEqual(one.state.search.selfFound.result)
    expect(summary(two.state)).toMatchObject(withFormer(8, 3))
    expect(fake.gets()).not.toContain(failuresPath('completed'))
    expect(fake.gets()).toContain(stuckPath)
  })

  it('reads only two App slugs', () => {
    expect(readApps('nibfin', 'nibfin-plus')).toEqual(apps)
    for (const bad of [undefined, '', '-a', 'A', 'a b', 'a repo:o/r', 'a/b', 'a'.repeat(65)]) {
      expect(readApps(bad, 'nibfin-plus')).toBeNull()
      expect(readApps('nibfin', bad)).toBeNull()
    }
  })

  it('has the App names configured in wrangler.jsonc', () => {
    const text = readFileSync(fileURLToPath(new URL('wrangler.jsonc', import.meta.url).href), 'utf8')
    const config = JSON.parse(text.replace(/^\s*\/\/.*$/gm, '')) as { vars: Record<string, string> }
    expect(readApps(config.vars.NIBFIN_APP, config.vars.PLUS_APP)).toEqual(apps)
  })

  it('takes the Spec, Proposal and Website error requests off the counts', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 71, 25, 2)
    fake.set(
      specPath(),
      {
        total_count: 4,
        items: [
          requestJSON(plus, 'Spec updated', 'completed'),
          requestJSON(plus, 'Proposal updated', 'completed'),
          requestJSON(plus, 'Spec updated', 'not_planned'),
          // A failure whose title merely has the word, and a user's request with an update title, stay counted.
          requestJSON(plus, 'Scenario failed: the page was updated', 'completed'),
          requestJSON('someone', 'Spec updated', 'completed'),
        ],
      },
      null,
    )
    fake.set(websitePath(), { total_count: 1, items: [requestJSON(plus, 'Website error: boom', 'not_planned'), requestJSON(app, 'Website error: x', 'not_planned')] }, null)
    const { state, errors } = await first(fake)
    expect(errors).toEqual([])
    expect(summary(state)).toMatchObject({ ...withFormer(69, 23), stuck: 2 })
    expect(JSON.stringify(summary(state))).not.toContain('Spec')
  })

  it('takes the CodeQL, dependency and language security requests off the counts', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 20, 10)
    fake.set(codeqlPath(), { total_count: 4, items: [requestJSON(plus, 'CodeQL alerts', 'completed'), requestJSON(plus, 'CodeQL alerts', 'not_planned'), requestJSON(plus, 'CodeQL alerts found', 'completed'), requestJSON('someone', 'CodeQL alerts', 'completed')] }, null)
    fake.set(
      dependencyPath(),
      {
        total_count: 5,
        items: [
          requestJSON(plus, 'Dependency vulnerabilities', 'completed'),
          requestJSON(plus, 'Dependency updates', 'not_planned'),
          requestJSON(plus, 'Scenario failed: Dependency missing', 'completed'),
          requestJSON(app, 'Dependency updates', 'completed'),
        ],
      },
      null,
    )
    fake.set(
      languagePath(),
      { total_count: 3, items: [requestJSON(plus, 'Language security updates', 'completed'), requestJSON(plus, 'Language security updates: owner action', 'not_planned'), requestJSON(plus, 'Language security updates soon', 'completed')] },
      null,
    )
    const { state, errors } = await first(fake)
    expect(errors).toEqual([])
    // Excluded: completed 3 (CodeQL, vulnerabilities, language), not planned 3.
    expect(summary(state)).toMatchObject(withFormer(17, 7))
  })

  it('takes the language version upgrade requests off the counts', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 20, 10)
    fake.set(
      languagePath(),
      {
        total_count: 5,
        items: [
          requestJSON(plus, 'Language version upgrade: Node.js 24', 'completed'),
          requestJSON(plus, 'Language version upgrade: Java 25', 'not_planned'),
          requestJSON('someone', 'Language version upgrade: Node.js 24', 'completed'),
          requestJSON(plus, 'Language version upgrades soon', 'completed'),
        ],
      },
      null,
    )
    const { state, errors } = await first(fake)
    expect(errors).toEqual([])
    // Excluded: completed 1, not planned 1.
    expect(summary(state)).toMatchObject(withFormer(19, 9))
  })

  it('subtracts a "Dependency updates" request once, though the spec list returns it too', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 10, 5)
    const both = requestJSON(plus, 'Dependency updates', 'completed')
    fake.set(specPath(), { total_count: 1, items: [both] }, null)
    fake.set(dependencyPath(), { total_count: 1, items: [both] }, null)
    const { state } = await first(fake)
    expect(summary(state)).toMatchObject(withFormer(9, 5))
  })

  it('reads every page of a new candidate list and fails on incomplete results', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 200, 0)
    const full = Array.from({ length: 100 }, () => requestJSON(plus, 'Dependency vulnerabilities', 'completed'))
    fake.set(dependencyPath(1), { total_count: 130, items: full }, null)
    fake.set(dependencyPath(2), { total_count: 130, items: full.slice(0, 30) }, null)
    const one = await first(fake)
    expect(fake.gets()).toContain(dependencyPath(2))
    expect(fake.gets()).not.toContain(dependencyPath(3))
    expect(summary(one.state)).toMatchObject({ failures: withFormer(70, 0).failures })
    fake.set(languagePath(), { total_count: 0, incomplete_results: true, items: [] }, null)
    const two = await run(fake, one.state, t0 + slow)
    expect(summary(two.state)?.error?.message).toContain('incomplete')
    expect(two.state.search.selfFound.result).toEqual(one.state.search.selfFound.result)
  })

  it('reuses the stored new parts on 304', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 8, 3)
    fake.set(codeqlPath(), { total_count: 1, items: [requestJSON(plus, 'CodeQL alerts', 'completed')] }, 'W/"q"')
    fake.set(languagePath(), { total_count: 1, items: [requestJSON(plus, 'Language security updates', 'not_planned')] }, 'W/"l"')
    const one = await first(fake)
    expect(summary(one.state)).toMatchObject(withFormer(7, 2))
    const two = await run(fake, one.state, t0 + slow)
    expect(two.errors).toEqual([])
    expect(fake.gets()).toContain(codeqlPath())
    expect(summary(two.state)).toMatchObject(withFormer(7, 2))
    expect(two.state.search.selfFound.result).toEqual(one.state.search.selfFound.result)
  })

  it('subtracts a Website error whose title says "updated" once, though both lists return it', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 10, 5)
    const both = requestJSON(plus, "Website error: Cannot read properties of undefined (reading 'updated')", 'completed')
    fake.set(specPath(), { total_count: 2, items: [both, requestJSON(plus, 'Spec updated', 'completed')] }, null)
    fake.set(websitePath(), { total_count: 1, items: [both] }, null)
    const { state, errors } = await first(fake)
    expect(errors).toEqual([])
    expect(summary(state)).toMatchObject({ ...withFormer(8, 5) })
  })

  it('reads every page of a candidate list up to the first short page', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 200, 0)
    const full = Array.from({ length: 100 }, () => requestJSON(plus, 'Spec updated', 'completed'))
    fake.set(specPath(1), { total_count: 130, items: full }, null)
    fake.set(specPath(2), { total_count: 130, items: full.slice(0, 30) }, null)
    const { state } = await first(fake)
    expect(fake.gets()).toContain(specPath(2))
    expect(fake.gets()).not.toContain(specPath(3))
    expect(summary(state)).toMatchObject({ failures: withFormer(70, 0).failures })
  })

  it('is null before the first read, then keeps the counts on a failure with the error', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 5, 2, 1)
    fake.fail(websitePath(), 500, 'boom')
    const one = await first(fake)
    expect(summary(one.state)).toMatchObject({ created: 50, delivered: 42, failures: null, duplicates: null, stuck: 1 })
    expect(summary(one.state)?.error?.message).toContain('HTTP 500')
    expect(summary(one.state)?.days).toHaveLength(7)
    fake.set(websitePath(), { total_count: 0, items: [] }, null)
    const two = await run(fake, one.state, t0 + slow)
    expect(summary(two.state)).toMatchObject({ ...withFormer(5, 2), stuck: 1 })
    expect(summary(two.state)?.error).toBeUndefined()
    // A total that changes while the exclusion list fails is never mixed with the old list.
    setCounts(fake, 9, 3, 4)
    fake.fail(websitePath(), 502, 'bad')
    const three = await run(fake, two.state, t0 + 2 * slow)
    expect(summary(three.state)).toMatchObject({ ...withFormer(5, 2), stuck: 4 })
    expect(summary(three.state)?.error?.message).toContain('HTTP 502')
    expect(three.state.search.selfFound.result).toEqual(two.state.search.selfFound.result)
  })

  it('fails on a search without total_count or with incomplete results', async () => {
    const fake = new FakeGitHub()
    fake.set(failuresPath('completed'), { items: [] }, null)
    const one = await first(fake)
    expect(summary(one.state)?.failures).toBeNull()
    expect(summary(one.state)?.error?.message).toContain('no total_count')
    fake.set(failuresPath('completed'), { total_count: 3, items: [] }, null)
    fake.set(specPath(), { total_count: 0, incomplete_results: true, items: [] }, null)
    const two = await run(fake, one.state, t0 + slow)
    expect(summary(two.state)?.failures).toBeNull()
    expect(summary(two.state)?.error?.message).toContain('incomplete')
  })

  it('keeps the stored parts on 304', async () => {
    const fake = new FakeGitHub()
    setCounts(fake, 8, 3, 2)
    fake.set(failuresPath('completed'), { total_count: 8, items: [] }, 'W/"c"')
    fake.set(failuresPath('not-planned'), { total_count: 3, items: [] }, 'W/"n"')
    fake.set(specPath(), { total_count: 1, items: [requestJSON(plus, 'Spec updated', 'completed')] }, 'W/"s"')
    fake.set(websitePath(), { total_count: 0, items: [] }, 'W/"w"')
    fake.set(stuckPath, { total_count: 2, items: [] }, 'W/"k"')
    const one = await first(fake)
    expect(summary(one.state)).toMatchObject({ ...withFormer(7, 3), stuck: 2 })
    const two = await run(fake, one.state, t0 + slow)
    expect(two.errors).toEqual([])
    expect(fake.gets()).toContain(specPath())
    expect(summary(two.state)).toMatchObject({ ...withFormer(7, 3), stuck: 2 })
    expect(two.state.search.selfFound.result).toEqual(one.state.search.selfFound.result)
  })

  it('reads again no sooner than 60 s after a read', async () => {
    const fake = new FakeGitHub()
    const one = await first(fake)
    const two = await run(fake, one.state, t0 + minInterval)
    expect(fake.gets().filter((p) => p === failuresPath('completed') || p === stuckPath || p === specPath())).toEqual([])
    const three = await run(fake, two.state, t0 + slow)
    expect(fake.gets()).toEqual(expect.arrayContaining([failuresPath('completed'), failuresPath('not-planned'), specPath(), websitePath(), stuckPath]))
    expect(three.errors).toEqual([])
  })

  it('loads a state stored without the new probes', async () => {
    const fake = new FakeGitHub()
    const one = await first(fake)
    const stored = JSON.parse(JSON.stringify(one.state)) as State
    const search = stored.search as unknown as Record<string, unknown>
    delete search.selfFound
    delete search.stuck
    const loaded = loadedState(stored)
    expect(loaded.search.selfFound.result).toBeNull()
    expect(loaded.search.stuck.result).toBeNull()
    const two = await run(fake, loaded, t0 + minInterval)
    expect(two.errors).toEqual([])
    expect(summary(two.state)).toMatchObject({ ...formerOnly, stuck: 0 })
  })
})
