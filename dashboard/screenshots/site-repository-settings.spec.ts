import { expect, test } from '@playwright/test'

import { open, sectionsOpenWithSummary } from './site-support'

// The Repository settings group of the website: the parts of the Setup page
// about branch protection, required reviews, .nibfin/settings.json and the Job
// environment.

test('the Setup sections about repository settings open with a summary', async ({ page }) => {
  const errors = await open(page, 'setup/', 'dark', 1280)
  const setup = await sectionsOpenWithSummary(page)
  const mine = ['default-branch-protection', 'required-reviews', 'nibfinsettingsjson', 'job-environment']
  expect(setup.map((s) => s.id).filter((id) => mine.includes(id))).toEqual(mine)
  for (const s of setup.filter((s) => mine.includes(s.id))) expect(s, s.id).toEqual({ id: s.id, summary: true })
  expect(errors).toEqual([])
})
