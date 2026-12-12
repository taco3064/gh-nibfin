import { expect, test } from '@playwright/test'

import { diagramTests, open } from './site-support'

// The Run Nibfin group of the website: its parent page and its Dashboard,
// Stations and Teams and hosting pages.

// The parent page leads with a card for each thing you run, each linking to
// its page, and a line to the Dashboard.
test('the Run Nibfin page leads with three cards and a Dashboard link', async ({ page }) => {
  const errors = await open(page, 'setup/', 'dark', 1280)
  const cards = page.locator('.sl-markdown-content article.card')
  await expect(cards).toHaveCount(3)
  for (const slug of ['stations', 'repository-settings', 'teams-and-hosting']) {
    await expect(page.locator(`.sl-markdown-content article.card a[href="${slug}/"]`), slug).toHaveCount(1)
  }
  await expect(page.locator('.sl-markdown-content a[href="dashboard/"]')).toHaveCount(1)
  expect(errors).toEqual([])
})

// No page of the group opens with an "In this section" card, and every anchor
// that other pages link to still exists exactly once.
test('the group pages have no summary card and keep their anchors', async ({ page }) => {
  const anchors: Record<string, string[]> = {
    'setup/dashboard/': ['person', 'repositories', 'station', 'operations'],
    'setup/stations/': [
      'adding-a-station',
      'concurrent-jobs-and-the-resource-budget',
      'what-more-concurrent-jobs-cost',
      'verification-jobs',
      'always-on',
      'removing-a-provider',
      'offline-stations',
      'choosing-a-stations-model',
    ],
    'setup/teams-and-hosting/': ['collaborators', 'joining', 'withdrawing-access', 'hosting', 'for-the-installations-admin', 'for-the-hosting-operator'],
  }
  for (const [path, ids] of Object.entries(anchors)) {
    const errors = await open(page, path, 'dark', 1280)
    await expect(page.getByText('In this section', { exact: true }), path).toHaveCount(0)
    for (const id of ids) await expect(page.locator(`.sl-markdown-content [id="${id}"]`), `${path}#${id}`).toHaveCount(1)
    expect(errors).toEqual([])
  }
})

// The Dashboard shows its three views as images.
test('the Dashboard page shows its three views', async ({ page }) => {
  const errors = await open(page, 'setup/dashboard/', 'dark', 1280)
  await expect(page.locator('.sl-markdown-content img')).toHaveCount(3)
  expect(errors).toEqual([])
})

// Stations says what the cost of more concurrent jobs is in four cards.
test('the Stations page lists four costs of more concurrent jobs', async ({ page }) => {
  const errors = await open(page, 'setup/stations/', 'dark', 1280)
  await expect(page.locator('.sl-markdown-content article.card')).toHaveCount(4)
  expect(errors).toEqual([])
})

diagramTests('setup/stations/', [{ name: 'station', caption: 'A station', items: 4, first: 'nibfin-host', shown: ['LR', 'TB', 'stacked'] }])
