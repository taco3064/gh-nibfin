// One real self-repair case from Nibfin's own repository taco3064/gh-nibfin,
// read from GitHub on 2026-12-12 (public Issues, pull requests and Actions
// runs). Nothing here is illustrative. Times are UTC.

export interface CaseLink {
  label: string
  href: string
}

export interface CaseStep {
  at: string
  title: string
  detail?: string
  links: CaseLink[]
}

const repo = 'https://github.com/taco3064/gh-nibfin'

export const selfRepairCase: CaseStep[] = [
  {
    at: '2026-12-12T04:11:42Z',
    title: 'Issue opened',
    detail: 'Arrange the website into sidebar groups of parent and child pages.',
    links: [{ label: 'Issue #703', href: `${repo}/issues/703` }],
  },
  {
    at: '2026-12-12T05:29:31Z',
    title: 'Merged and delivered',
    links: [{ label: 'PR #714', href: `${repo}/pull/714` }],
  },
  {
    at: '2026-12-12T05:29:53Z',
    title: 'Verification after the merge failed',
    detail: 'The test stage of the CI run failed.',
    links: [{ label: 'CI run', href: `${repo}/actions/runs/48936497900` }],
  },
  {
    at: '2026-12-12T05:31:16Z',
    title: 'Failure filed automatically',
    detail: 'Verification failed: test (ci.yml).',
    links: [{ label: 'Request #715', href: `${repo}/issues/715` }],
  },
  {
    at: '2026-12-12T05:39:47Z',
    title: 'Fix opened',
    detail: "Read the architecture figure's badge terms from the How it works Security page.",
    links: [{ label: 'Issue #716', href: `${repo}/issues/716` }],
  },
  {
    at: '2026-12-12T07:07:14Z',
    title: 'Fix merged and delivered',
    links: [{ label: 'PR #730', href: `${repo}/pull/730` }],
  },
  {
    at: '2026-12-12T07:07:39Z',
    title: 'Verified and deployed',
    detail: 'The CI run passed, then the site deployed.',
    links: [
      { label: 'CI run', href: `${repo}/actions/runs/48945250829` },
      { label: 'Deploy run', href: `${repo}/actions/runs/48945567927` },
    ],
  },
]

const minutes = (from: string, to: string) => Math.round((new Date(to).getTime() - new Date(from).getTime()) / 60000)

// repairSpan is the time from the failed verification to the green one,
// as "1 h 38 min".
export function repairSpan(steps: CaseStep[] = selfRepairCase): string {
  const failed = steps.find((s) => s.title.startsWith('Verification after the merge failed'))
  const passed = steps.find((s) => s.title.startsWith('Verified'))
  if (!failed || !passed) return ''
  const total = minutes(failed.at, passed.at)
  const h = Math.floor(total / 60)
  return h > 0 ? `${h} h ${total % 60} min` : `${total} min`
}

const time = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hour12: false, timeZone: 'Asia/Taipei' })

/** A step's time as the site shows it, in Asia/Taipei. */
export const caseTime = (at: string) => time.format(new Date(at))

/** The line that opens the case. */
export const caseSummary = () => `A real case: from the failed verification to the green one took ${repairSpan()}. Times are Asia/Taipei.`
