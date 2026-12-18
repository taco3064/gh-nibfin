// The fixed, fictional Changelog data of a build without a GitHub token (CI,
// screenshots and local builds). Fixed dates keep screenshots the same from day
// to day.

import { groupWeeks, taipeiDate, type Changelog, type ClosedIssue, type Release } from '@/app/lib/changelog'

const now = new Date('2026-03-18T04:00:00Z')

const release = (repo: string, version: string, date: string, extra: Partial<Release> = {}): Release => ({
  version,
  url: `https://github.com/${repo}/releases/tag/${version}`,
  date,
  prerelease: false,
  ...extra,
})

const run = (id: number) => `https://github.com/taco3064/nibfin-e2e/actions/runs/${id}`

const ghNibfin = 'taco3064/gh-nibfin'
const core = 'taco3064/nibfin-core'

const issue = (repo: string, number: number, closedAt: string, title: string): ClosedIssue => ({
  repo: `taco3064/${repo}`,
  number,
  title,
  url: `https://github.com/taco3064/${repo}/issues/${number}`,
  closedAt,
})

const issues: ClosedIssue[] = [
  issue('nibfin-core', 101, '2026-03-17T02:00:00Z', 'Sample: retry a station that lost its connection'),
  issue('gh-nibfin', 102, '2026-03-17T01:00:00Z', 'Sample: show the queue position of a waiting Job on the Dashboard, with the reason it has not started yet and the station it will most likely run on'),
  issue('nibfin-e2e', 103, '2026-03-16T03:00:00Z', 'Sample: cover the station removal journey'),
  // No nibfin-plugin Issue this week.
  issue('nibfin-core', 90, '2026-03-11T02:00:00Z', 'Sample: list the token usage of each stage'),
  issue('gh-nibfin', 91, '2026-03-10T02:00:00Z', 'Sample: explain a failed login in the status output'),
  issue('nibfin-e2e', 92, '2026-03-10T01:00:00Z', 'Sample: check the upgrade from the previous release'),
  issue('nibfin-plugin', 93, '2026-03-09T02:00:00Z', 'Sample: group repeated failure reports'),
  issue('gh-nibfin', 80, '2026-03-04T02:00:00Z', 'Sample: keep the sidebar open on the current page'),
  issue('nibfin-core', 70, '2026-02-25T02:00:00Z', 'Sample: shorten the delivery comment'),
  issue('nibfin-plugin', 60, '2026-02-18T02:00:00Z', 'Sample: name the source of a specification update'),
]

export const sampleChangelog: Changelog = {
  source: 'sample',
  date: taipeiDate(now.getTime()),
  releases: [
    {
      repo: ghNibfin,
      releases: [
        release(ghNibfin, 'v0.7.0', '2026-03-16', { verification: run(7000) }),
        release(ghNibfin, 'v0.6.0', '2026-03-02'),
        release(ghNibfin, 'v0.5.0', '2026-02-16', { verification: run(5000) }),
        release(ghNibfin, 'v0.4.0', '2026-02-02', { verification: run(4000) }),
        release(ghNibfin, 'v0.3.0', '2026-01-19', { verification: run(3000) }),
        release(ghNibfin, 'v0.2.0', '2026-01-05', { verification: run(2000) }),
        release(ghNibfin, 'v0.1.0', '2025-12-22'),
      ],
    },
    {
      repo: core,
      releases: [
        release(core, 'plugin-v0.2.0-rc.1', '2026-03-12', { prerelease: true }),
        release(core, 'v0.1.0', '2026-02-09'),
      ],
    },
  ],
  weeks: groupWeeks(now, issues),
}
