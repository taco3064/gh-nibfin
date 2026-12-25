// One real self-repair case from taco3064/nfex-ctfd, an upgrade of an old open
// source project, read from GitHub on 2026-12-25 (public Issues, pull requests,
// commit status and Actions runs). Nothing here is illustrative. Times are UTC.

import type { CaseStep } from './self-repair-case'

const repo = 'https://github.com/taco3064/nfex-ctfd'

export const ctfdRepairCase: CaseStep[] = [
  {
    at: '2026-12-24T16:42:39Z',
    title: 'Change merged',
    detail: 'It added a test that sends true for a whole-number field.',
    links: [
      { label: 'Issue #21', href: `${repo}/issues/21` },
      { label: 'PR #74', href: `${repo}/pull/74` },
    ],
  },
  {
    at: '2026-12-24T17:04:26Z',
    title: 'Tests after the merge failed on PostgreSQL',
    detail: 'PostgreSQL refuses true in a whole-number column; SQLite accepts it.',
    links: [{ label: 'Test run', href: `${repo}/actions/runs/51627304661` }],
  },
  {
    at: '2026-12-24T17:04:41Z',
    title: 'Nibfin opened a request by itself',
    links: [{ label: 'Request #75', href: `${repo}/issues/75` }],
  },
  {
    at: '2026-12-24T17:07:38Z',
    title: 'The request became a fix Issue',
    links: [{ label: 'Issue #76', href: `${repo}/issues/76` }],
  },
  {
    at: '2026-12-24T17:57:39Z',
    title: 'Fix merged',
    links: [{ label: 'PR #79', href: `${repo}/pull/79` }],
  },
  {
    at: '2026-12-24T18:18:28Z',
    title: 'Merge commit c1b0264 verified',
    links: [
      { label: 'Test run', href: `${repo}/actions/runs/51639157766` },
      { label: 'E2E run', href: `${repo}/actions/runs/51642021797` },
    ],
  },
]

/** The line that opens the case. */
export const ctfdCaseSummary =
  'The fix merged 75 minutes after the change whose test showed the failure, and no person took part in the repair. Verification passed about 96 minutes after that change. Times are Asia/Taipei.'
