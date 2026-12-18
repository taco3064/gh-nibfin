// The data of the website's Changelog page and the pure functions that shape
// it: the GitHub Releases of gh-nibfin and nibfin-core, and the Issues the four
// Nibfin repositories delivered in each of the last 8 weeks (Proposal R9.85).
// Weeks start on Monday 00:00 in Taipei.

import { repos } from '@/worker/state'

export const releaseRepos = ['taco3064/gh-nibfin', 'taco3064/nibfin-core'] as const

export interface Release {
  version: string
  url: string
  // The Taipei date it was published, as "2026-12-18".
  date: string
  prerelease: boolean
  // The nibfin-e2e Actions run named in the release body, when there is one.
  verification?: string
}

export interface DeliveredIssue {
  number: number
  title: string
  url: string
}

export interface Week {
  // The Monday and Sunday of the week, as Taipei dates.
  start: string
  end: string
  // Every repository of repos, in that order, including those with no Issue.
  repos: { repo: string; issues: DeliveredIssue[] }[]
}

export interface ChangelogData {
  // The Taipei date the data was read.
  date: string
  releases: { repo: string; releases: Release[] }[]
  // The newest week, which is still running, comes first.
  weeks: Week[]
}

// source says where the data comes from: the GitHub API, the fixed sample of a
// build without a token, or nowhere because the read failed.
export type Changelog = ({ source: 'github' | 'sample' } & ChangelogData) | { source: 'unavailable' }

export const deliveredNote = 'These changes are merged but may not be in the latest release.'
export const releasesUnavailable = 'The releases could not be read for this build. See them on GitHub:'
export const deliveredUnavailable = 'The list of delivered Issues could not be read for this build.'

const day = 24 * 60 * 60 * 1000
// Taipei is UTC+8 all year.
const taipeiOffset = 8 * 60 * 60 * 1000

export const taipeiDate = (time: number): string => new Date(time + taipeiOffset).toISOString().slice(0, 10)

// weekStarts lists the Monday 00:00 (Taipei) of the last 8 weeks, as epoch
// milliseconds, the running week first.
export function weekStarts(now: Date): number[] {
  const local = now.getTime() + taipeiOffset
  const midnight = local - (local % day)
  const sinceMonday = (new Date(midnight).getUTCDay() + 6) % 7
  const monday = midnight - sinceMonday * day - taipeiOffset
  return Array.from({ length: 8 }, (_, i) => monday - i * 7 * day)
}

export type ClosedIssue = DeliveredIssue & { repo: string; closedAt: string }

// groupWeeks puts each Issue in the week it was closed; an Issue closed outside
// the 8 weeks is left out.
export function groupWeeks(now: Date, issues: ClosedIssue[]): Week[] {
  return weekStarts(now).map((start) => ({
    start: taipeiDate(start),
    end: taipeiDate(start + 6 * day),
    repos: repos.map((repo) => ({
      repo,
      issues: issues
        .filter((i) => {
          const closed = Date.parse(i.closedAt)
          return i.repo === repo && closed >= start && closed < start + 7 * day
        })
        .sort((a, b) => Date.parse(b.closedAt) - Date.parse(a.closedAt))
        .map(({ number, title, url }) => ({ number, title, url })),
    })),
  }))
}

// verificationUrl is the first nibfin-e2e Actions run URL in a release body. It
// ends at the run's last digit, so punctuation after it is left out.
export const verificationUrl = (body: string): string | undefined =>
  /https:\/\/github\.com\/taco3064\/nibfin-e2e\/actions\/runs\/\d+/.exec(body)?.[0]

export const shortRepo = (repo: string): string => repo.slice(repo.indexOf('/') + 1)

export const releasesPage = (repo: string): string => `https://github.com/${repo}/releases`

export const weekTotal = (week: Week): number => week.repos.reduce((sum, r) => sum + r.issues.length, 0)
