import { expect, test } from '@playwright/test'

import { open, sectionsOpenWithSummary } from './site-support'

// The Repository settings page of the website: branch protection, required
// reviews, .nibfin/settings.json, the Job environment and Upgrading.

test('the repository settings sections open with a summary', async ({ page }) => {
  const errors = await open(page, 'setup/repository-settings/', 'dark', 1280)
  const setup = await sectionsOpenWithSummary(page)
  const mine = ['nibfinsettingsjson', 'job-environment', 'default-branch-protection', 'required-reviews']
  expect(setup.map((s) => s.id).filter((id) => mine.includes(id))).toEqual(mine)
  for (const s of setup.filter((s) => mine.includes(s.id))) expect(s, s.id).toEqual({ id: s.id, summary: true })
  const ids = setup.map((s) => s.id)
  expect(ids[ids.length - 1], 'Upgrading is the last section').toBe('upgrading')
  expect(errors).toEqual([])
})
