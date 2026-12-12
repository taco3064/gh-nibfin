import { expect, test } from '@playwright/test'

import { open, sectionsOpenWithSummary } from './site-support'

// The Run Nibfin group of the website: its Stations, Dashboard and Teams and
// hosting pages.

// The Stations and Dashboard pages open with a summary card, and the Dashboard
// shows its three views as images.
test('the Stations and Dashboard pages open with a summary card', async ({ page }) => {
  for (const path of ['setup/stations/', 'setup/dashboard/']) {
    const errors = await open(page, path, 'dark', 1280)
    const first = page.locator('.sl-markdown-content > :first-child')
    await expect(first, path).toHaveClass(/card/)
    expect((await first.textContent())!.trim().length, path).toBeGreaterThan('In this section'.length)
    expect(errors).toEqual([])
  }
  const errors = await open(page, 'setup/dashboard/', 'dark', 1280)
  await expect(page.locator('.sl-markdown-content img')).toHaveCount(3)
  expect(errors).toEqual([])
})

// Every top-level section of Teams and hosting opens with a summary card.
test('the Teams and hosting sections open with a summary', async ({ page }) => {
  const errors = await open(page, 'setup/teams-and-hosting/', 'dark', 1280)
  const sections = await sectionsOpenWithSummary(page)
  expect(sections.map((s) => s.id)).toEqual(['collaborators', 'hosting'])
  for (const s of sections) expect(s, s.id).toEqual({ id: s.id, summary: true })
  expect(errors).toEqual([])
})
