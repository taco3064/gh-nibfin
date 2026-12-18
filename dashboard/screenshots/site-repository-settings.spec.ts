import { expect, test } from '@playwright/test'

import { diagramTests, open } from './site-support'

// The Repository settings page of the website: branch protection, required
// reviews, .nibfin/settings.json, the Job environment and Upgrading.

// Every anchor other pages link to or forward to; each must stay on an element
// that is visible without opening a disclosure: a heading, or the title of a
// closed block.
const anchors = [
  'nibfinsettingsjson', 'tools', 'skills', 'models', 'offlinerequeueminutes', 'checks', 'verify', 'waitforci',
  'protected-paths', 'job-environment', 'what-is-built-in', 'the-containerfile', 'building-and-caching',
  'which-work-uses-it', 'when-the-build-fails', 'not-supported', 'examples', 'default-branch-protection',
  'required-reviews', 'upgrading', 'moving-from-nibfinjson', 'settings-that-need-a-newer-image', 'containerfile-support',
]

test('the figure leads the repository settings page and its sections keep their order', async ({ page }) => {
  const errors = await open(page, 'setup/repository-settings/', 'dark', 1280)
  const content = page.locator('.sl-markdown-content')
  const leads = await content.evaluate((c) => {
    const figure = c.querySelector('figure')
    const first = c.querySelector('h2, table, details, .card')
    return figure?.getAttribute('data-diagram') === 'repository-files' && !!first && Boolean(figure.compareDocumentPosition(first) & Node.DOCUMENT_POSITION_FOLLOWING)
  })
  expect(leads).toBe(true)
  expect(await content.locator('h2').evaluateAll((hs) => hs.map((h) => h.id))).toEqual([
    'nibfinsettingsjson', 'job-environment', 'default-branch-protection', 'required-reviews', 'upgrading',
  ])
  expect(errors).toEqual([])
})

test('every anchor exists once and is inside no closed disclosure', async ({ page }) => {
  const errors = await open(page, 'setup/repository-settings/', 'dark', 1280)
  for (const id of anchors) {
    const target = page.locator(`main [id="${id}"]`)
    await expect(target, id).toHaveCount(1)
    expect(await target.evaluate((el) => el.parentElement!.closest('details') === null), `${id} is inside no <details>`).toBe(true)
    await expect(target, id).toBeVisible()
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
