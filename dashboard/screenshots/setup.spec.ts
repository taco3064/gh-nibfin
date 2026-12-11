import { expect, test, type Page } from '@playwright/test'

import { commands, setupCommand } from './command-fixtures'
import { expectClean, expectGutter, expectNonce, fulfillPlanStream, prepare, shot, storageKey, widths } from './support'

// Screenshots and checks of gh nibfin setup in the Station view: the card
// that opens it, its dialog's form, preview, the authorization and install
// steps and the read-back. Every API answer is a fictional mock.

const themes = ['dark', 'light'] as const

const step = (id: string, action: string, target: string, extra: Record<string, unknown> = {}) => ({
  id,
  action,
  target,
  noChange: false,
  afterStart: false,
  ...extra,
})

const check = (id: string, action: string, target: string, confirmed: boolean, state: string, reason?: string) => ({
  id,
  action,
  target,
  confirmed,
  state,
  ...(reason && { reason }),
})

const installURL = 'https://github.com/apps/nibfin/installations/new'
const deviceURL = 'https://github.com/login/device'
const installNote = 'Install the Nibfin App: choose octo-cat, choose the repositories, then Install'

const plan = {
  operation: 'setup',
  steps: [
    step('owner', 'install for account', 'octo-cat', { detail: 'the current gh account', current: 'signed in', next: 'signed in', noChange: true }),
    step('login:nibfin', 'authorize', 'Nibfin App nibfin', {
      detail: 'with a device code; the token is kept on this machine',
      current: 'not authorized',
      next: 'authorized',
    }),
    step('install', 'check or open', 'installation of nibfin on octo-cat', { detail: 'checked after authorization', next: 'installed', afterStart: true }),
  ],
  notes: [`When the App is not installed yet, setup opens ${installURL}: choose the account octo-cat, choose the repositories, then Install.`],
  confirm: true,
  readOnly: false,
}

const progress = (id: string, phase: string) => JSON.stringify({ event: 'progress', progress: { id, action: 'x', target: id, phase } })
const loginStep = (provider: string, kind: string, extra: Record<string, unknown> = {}) =>
  JSON.stringify({ event: 'login_step', step: { provider, kind, ...extra } })

const applyLines = [
  progress('login:nibfin', 'started'),
  loginStep('nibfin', 'open_url', { url: deviceURL, message: 'Authorize gh nibfin for the Nibfin App' }),
  loginStep('nibfin', 'device_code', { code: 'QWER-TY12' }),
  loginStep('nibfin', 'succeeded', { message: 'the Nibfin App is authorized as octo-cat' }),
  progress('login:nibfin', 'done'),
  progress('install', 'started'),
  loginStep('github', 'open_url', { url: installURL, message: installNote }),
  loginStep('github', 'succeeded', { message: 'the Nibfin App is installed on selected repositories' }),
  progress('install', 'done'),
  JSON.stringify({
    event: 'result',
    result: {
      account: { login: 'octo-cat', type: 'User' },
      installation: { id: 12345678, repository_selection: 'selected' },
      repositories: { names: ['octo-cat/a-repository-with-a-rather-long-name', 'octo-cat/app'], complete: true },
      pending: {
        permissions: { workflows: 'write' },
        events: ['issues'],
        accept_url: 'https://github.com/settings/installations/12345678/permissions/update',
      },
      items: [
        check('owner', 'install for account', 'octo-cat', true, 'signed in'),
        check('login:nibfin', 'authorize', 'Nibfin App nibfin', true, 'authorized as octo-cat'),
        check('install', 'check or open', 'installation of nibfin on octo-cat', true, 'installed on selected repositories'),
      ],
      notes: [
        'The installation has not accepted permission workflows: write, event issues; its admin accepts them at https://github.com/settings/installations/12345678/permissions/update',
      ],
    },
  }),
]

const tab = (page: Page, name: string) => page.getByRole('tablist', { name: 'Views' }).getByRole('tab', { name })

async function open(page: Page, width: number, theme: (typeof themes)[number]) {
  await page.setViewportSize({ width, height: 900 })
  await page.addInitScript(([k, t]) => localStorage.setItem(k, t), [storageKey, theme])
  const w = await prepare(page)
  const plans: unknown[] = []
  await page.route('**/api/commands', (route) => route.fulfill({ json: { commands: [...commands, setupCommand] } }))
  await page.route('**/api/commands/setup/plan/stream', (route) => {
    plans.push(route.request().postDataJSON())
    return fulfillPlanStream(route, { id: 'PLANSETUP', plan })
  })
  await page.route('**/api/plans/PLANSETUP/apply', (route) =>
    route.fulfill({ status: 200, contentType: 'application/x-ndjson', body: applyLines.join('\n') + '\n' }),
  )
  const res = await page.goto('/#proof=SCREENSHOT')
  await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
  await expectNonce(page, res)
  await expect(page.locator('[data-content] > *').first()).toBeVisible()
  await page.evaluate(() => document.fonts.ready.then(() => undefined))
  return { w, plans }
}

for (const width of widths) {
  for (const theme of themes) {
    test(`setup from the Station view at ${width}px, ${theme}`, async ({ page }) => {
      const { w, plans } = await open(page, width, theme)
      const sfx = `${theme}-${width}`
      await tab(page, 'Station').click()
      const card = page.locator('[data-card=setup]')
      await expect(card.getByRole('heading', { level: 2 })).toHaveText('Nibfin App')
      const button = card.getByRole('button', { name: 'Set up…' })
      await expect(button).toBeEnabled()
      await expectGutter(page)
      await card.scrollIntoViewIfNeeded()
      await shot(page, `setup-card-${sfx}`)

      await button.click()
      const dialog = page.getByRole('dialog')
      await expect(dialog.getByRole('heading', { level: 2 })).toHaveText('setup')
      await expect(dialog.getByLabel(/org/)).toBeEditable()
      await expectGutter(page)
      await shot(page, `setup-form-${sfx}`, false)

      await dialog.getByLabel(/org/).fill('')
      await dialog.getByRole('button', { name: 'Preview' }).click()
      await expect(dialog.locator('li[data-item="login:nibfin"]')).toContainText('Nibfin App')
      await expect(dialog.locator('li[data-item="install"]')).toContainText('installation of nibfin on octo-cat')
      await expect(dialog.locator('li[data-item="install"] [data-badge=after-start]')).toHaveText('Known during apply')
      await expectGutter(page)
      await shot(page, `setup-preview-${sfx}`, false)
      expect(plans).toEqual([{}])

      await dialog.getByRole('button', { name: 'Apply' }).click()
      await expect(dialog.locator('section[data-login="nibfin"] [aria-current=step]')).toContainText('Done')
      await expect(dialog.locator('section[data-login="github"] [aria-current=step]')).toContainText('Done')
      await expect(dialog.locator('li[data-item="install"]')).toContainText('installed on selected repositories')
      await expect(dialog.locator('section[data-login="github"] h3')).toHaveText('GitHub pages')
      await expect(dialog.locator('section[data-login="github"] [data-slot=login-note]')).toHaveText(installNote)
      await expect(dialog.locator('section[data-login="github"] [data-slot=login-message]')).toHaveText('Finished: the read-back items show the result.')
      await expect(dialog.locator('section[data-login="nibfin"] h3')).toHaveText('Authorize the Nibfin App')
      await expectGutter(page)
      await shot(page, `setup-result-${sfx}`, false)
      await dialog.locator('section[data-login="github"]').scrollIntoViewIfNeeded()
      await shot(page, `setup-result-steps-${sfx}`, false)
      await expectClean(w)
    })
  }
}
