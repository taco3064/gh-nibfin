import { expect, test } from '@playwright/test'

import { diagramTests, open, sectionsOpenWithSummary } from './site-support'

// The Repository settings page of the website: branch protection, required
// reviews, .nibfin/settings.json, the Job environment and Upgrading.

// Every anchor other pages link to or forward to; each must stay on an element
// that is visible without opening a disclosure.
const anchors = [
  'nibfinsettingsjson', 'tools', 'skills', 'models', 'offlinerequeueminutes', 'checks', 'verify', 'waitforci',
  'protected-paths', 'job-environment', 'what-is-built-in', 'the-containerfile', 'building-and-caching',
  'which-work-uses-it', 'when-the-build-fails', 'not-supported', 'examples', 'default-branch-protection',
  'required-reviews', 'upgrading', 'moving-from-nibfinjson', 'settings-that-need-a-newer-image', 'containerfile-support',
]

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

test('every anchor exists once and is outside a disclosure', async ({ page }) => {
  const errors = await open(page, 'setup/repository-settings/', 'dark', 1280)
  for (const id of anchors) {
    const target = page.locator(`main [id="${id}"]`)
    await expect(target, id).toHaveCount(1)
    expect(await target.evaluate((el) => el.closest('details') === null), `${id} is outside a <details>`).toBe(true)
  }
  expect(errors).toEqual([])
})

test('a disclosure opens from the keyboard', async ({ page }) => {
  const errors = await open(page, 'setup/repository-settings/', 'dark', 1280)
  const summary = page.locator('main details > summary').first()
  await expect(page.locator('main details')).not.toHaveCount(0)
  await summary.focus()
  await page.keyboard.press('Enter')
  await expect(page.locator('main details').first()).toHaveJSProperty('open', true)
  expect(errors).toEqual([])
})

diagramTests('setup/repository-settings/', [
  { name: 'repository-files', caption: 'What Nibfin reads in a repository', items: 6, first: '.nibfin/settings.json', shown: ['LR', 'TB', 'stacked'] },
])
