// Reads the Changelog page's data from the GitHub API while the site builds.
// Any failure gives "unavailable" for the whole page, so partial data is never
// shown as complete. The token is only sent to https://api.github.com.

import { z } from 'zod'

import { groupWeeks, releaseRepos, taipeiDate, verificationUrl, weekStarts, type Changelog, type ClosedIssue, type Release } from '@/app/lib/changelog'
import { repos } from '@/worker/state'

const api = 'https://api.github.com'
const timeLimit = 60_000

const link = z.string().startsWith('https://github.com/taco3064/')
const time = z.iso.datetime({ offset: true })

const releaseList = z.array(
  z.object({
    tag_name: z.string().min(1),
    html_url: link,
    draft: z.boolean(),
    prerelease: z.boolean(),
    // Null on a draft only.
    published_at: time.nullable(),
    body: z.string().nullish(),
  }),
)

const issueList = z.array(
  z.object({
    number: z.number().int(),
    title: z.string(),
    html_url: link,
    closed_at: time.nullable(),
    // The Issues list returns pull requests too, marked by this key.
    pull_request: z.unknown().optional(),
  }),
)

type Get = <T>(path: string, schema: z.ZodType<T[]>) => Promise<T[]>

// reader reads every page of a list, following the Link header's next page.
function reader(token: string, fetcher: typeof fetch, signal: AbortSignal): Get {
  const headers = {
    Accept: 'application/vnd.github+json',
    Authorization: `Bearer ${token}`,
    'X-GitHub-Api-Version': '2022-11-28',
  }
  return async <T>(path: string, schema: z.ZodType<T[]>) => {
    const items: T[] = []
    let next: string | undefined = `${api}${path}`
    while (next) {
      const url: URL = new URL(next)
      try {
        if (url.origin !== api) throw new Error(`the next page is on ${url.origin}`)
        // A redirect is an error: it could leave api.github.com.
        const response = await fetcher(url.href, { headers, signal, redirect: 'error' })
        if (!response.ok) throw new Error(`HTTP ${response.status}`)
        items.push(...schema.parse(await response.json()))
        next = /<([^>]*)>;\s*rel="next"/.exec(response.headers.get('link') ?? '')?.[1]
      } catch (error) {
        const cause = error instanceof z.ZodError ? 'an unexpected response' : String(error)
        throw new Error(`${url.pathname}${url.search}: ${cause}`, { cause: error })
      }
    }
    return items
  }
}

async function readReleases(get: Get, repo: string): Promise<Release[]> {
  const found = await get(`/repos/${repo}/releases?per_page=100`, releaseList)
  return found
    .filter((r) => !r.draft)
    .map((r) => {
      if (!r.published_at) throw new Error(`${repo}: the release ${r.tag_name} has no publish time`)
      return { published: Date.parse(r.published_at), release: r }
    })
    .sort((a, b) => b.published - a.published)
    .map(({ published, release }) => ({
      version: release.tag_name,
      url: release.html_url,
      date: taipeiDate(published),
      prerelease: release.prerelease,
      verification: verificationUrl(release.body ?? ''),
    }))
}

async function readIssues(get: Get, repo: string, since: string): Promise<ClosedIssue[]> {
  const found = await get(`/repos/${repo}/issues?labels=delivered&state=closed&since=${since}&per_page=100`, issueList)
  return found
    .filter((i) => i.pull_request === undefined)
    .map((i) => {
      if (!i.closed_at) throw new Error(`${repo}: the closed Issue ${i.number} has no close time`)
      return { repo, number: i.number, title: i.title, url: i.html_url, closedAt: i.closed_at }
    })
}

export async function readChangelog(token: string, now: Date, fetcher: typeof fetch): Promise<Changelog> {
  const get = reader(token, fetcher, AbortSignal.timeout(timeLimit))
  // An Issue closed since then was also updated since then, which is what the
  // list's since parameter filters on.
  const since = new Date(weekStarts(now).at(-1)!).toISOString()
  try {
    const [releases, issues] = await Promise.all([
      Promise.all(releaseRepos.map(async (repo) => ({ repo, releases: await readReleases(get, repo) }))),
      Promise.all(repos.map((repo) => readIssues(get, repo, since))),
    ])
    return { source: 'github', date: taipeiDate(now.getTime()), releases, weeks: groupWeeks(now, issues.flat()) }
  } catch (error) {
    // An error about an invalid header can quote the header's value.
    const cause = (error instanceof Error ? error.message : String(error)).replaceAll(token, '***')
    console.warn(`Changelog: GitHub could not be read, so the page links to GitHub Releases instead. ${cause}`)
    return { source: 'unavailable' }
  }
}
