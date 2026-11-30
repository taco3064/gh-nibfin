import { expect, test, type Page } from '@playwright/test'

import { commands, setupCommand } from './command-fixtures'
import { expectClean, expectGutter, expectNonce, fulfillPlanStream, prepare, shot, storageKey, widths } from './support'

// Screenshots and checks of gh nibfin setup in the Runner view: the card
// that opens it, its dialog's form, preview, the Cloudflare and GitHub steps
// and the read-back. Every API answer is a fictional mock.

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

const imageRef = 'ghcr.io/taco3064/nibfin@sha256:4f2a9c1d8e7b6a5f4e3d2c1b0a9f8e7d6c5b4a39e8d7c6b5a4f3e2d1c0b9a8f7'
const workerURL = 'https://nibfin-1234567.octo-cat.workers.dev'
const installURL = 'https://github.com/apps/nibfin-octo-cat/installations/new'

const plan = {
  operation: 'setup',
  steps: [
    step('owner', 'set up for account', 'octo-cat', { detail: 'the current gh account', current: 'signed in', next: 'signed in', noChange: true }),
    step('image', 'pull image', imageRef, { detail: 'podman machine nibfin-dev', current: 'present', next: 'present', noChange: true }),
    step('login:cloudflare', 'sign in to', 'Cloudflare', {
      detail: 'device approval in the Nibfin image container, every run; signed in for this run only, nothing stored',
      next: 'signed in for this run',
    }),
    step('subdomain', 'check or create', 'workers.dev subdomain', { detail: 'checked after the Cloudflare sign-in; created if missing', next: 'present', afterStart: true }),
    step('worker', 'check or deploy', 'Nibfin Worker nibfin-1234567', { detail: 'deployed from the image if missing or out of date', next: 'deployed', afterStart: true }),
    step('app', 'check or create', 'Nibfin App', { detail: 'created from a manifest with one Create click if there is none', next: 'usable', afterStart: true }),
    step('secrets', 'check or write', 'Worker secrets', { detail: 'NIBFIN_APP_PRIVATE_KEY and NIBFIN_WEBHOOK_SECRET; written if missing', next: 'present', afterStart: true }),
    step('hook', 'check or sync', 'App webhook', { detail: "points at the Worker's /webhook with the Worker's secret", next: 'matches the Worker', afterStart: true }),
    step('install', 'check or open', 'App installation', { detail: 'installed on all repositories; the install page opens if not', next: 'installed', afterStart: true }),
  ],
  notes: [
    'Every run asks for one Cloudflare device approval in the Nibfin image container; the sign-in ends with the run and nothing is stored.',
    'Items already in place are left as they are and read back as "No change needed".',
  ],
  confirm: true,
  readOnly: false,
}

const progress = (id: string, phase: string) => JSON.stringify({ event: 'progress', progress: { id, action: 'x', target: id, phase } })
const loginStep = (provider: string, kind: string, extra: Record<string, unknown> = {}) =>
  JSON.stringify({ event: 'login_step', step: { provider, kind, ...extra } })

const applyLines = [
  progress('login:cloudflare', 'started'),
  loginStep('cloudflare', 'open_url', { url: 'https://dash.cloudflare.com/oauth2/device?user_code=QWER-TY12', message: 'open this URL and approve the Cloudflare sign-in' }),
  loginStep('cloudflare', 'device_code', { code: 'QWER-TY12', message: 'check that Cloudflare shows this code' }),
  loginStep('cloudflare', 'succeeded', { message: 'Cloudflare sign-in finished' }),
  progress('login:cloudflare', 'done'),
  progress('subdomain', 'started'),
  progress('subdomain', 'done'),
  progress('app', 'started'),
  loginStep('github', 'open_url', { url: 'http://localhost:49213/start', message: "Create the Nibfin App on GitHub: the page opens GitHub's create page; click Create GitHub App" }),
  loginStep('github', 'succeeded', { message: 'the Nibfin App nibfin-octo-cat was created' }),
  progress('app', 'done'),
  progress('install', 'started'),
  loginStep('github', 'open_url', { url: installURL, message: 'Install the Nibfin App: choose All repositories, then click Install' }),
  loginStep('github', 'succeeded', { message: 'the install page opened; choose All repositories, then click Install' }),
  progress('install', 'done'),
  JSON.stringify({
    event: 'result',
    result: {
      workerUrl: workerURL,
      app: { clientId: 'Iv23liFICTIONAL0000', slug: 'nibfin-octo-cat', url: 'https://github.com/settings/apps/nibfin-octo-cat' },
      items: [
        check('owner', 'set up for account', 'octo-cat', true, 'signed in'),
        check('image', 'pull image', imageRef, true, 'present'),
        check('login:cloudflare', 'sign in to', 'Cloudflare', true, 'signed in for this run; nothing stored'),
        check('subdomain', 'check or create', 'workers.dev subdomain', true, 'created'),
        check('worker', 'check or deploy', 'Nibfin Worker nibfin-1234567', true, 'created'),
        check('app', 'check or create', 'Nibfin App', true, 'created'),
        check('secrets', 'check or write', 'Worker secrets', true, 'created'),
        check('hook', 'check or sync', 'App webhook', true, 'created'),
        check(
          'install',
          'check or open',
          'App installation',
          false,
          'install page opened',
          `finish installing the App at ${installURL}: choose All repositories, then Install; then run gh nibfin setup again`,
        ),
      ],
      notes: [],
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
    test(`setup from the Runner view at ${width}px, ${theme}`, async ({ page }) => {
      const { w, plans } = await open(page, width, theme)
      const sfx = `${theme}-${width}`
      await tab(page, 'Runners').click()
      const card = page.locator('[data-card=setup]')
      await expect(card.getByRole('heading', { level: 2 })).toHaveText('Nibfin App and Worker')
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
      await expect(dialog.locator('li[data-item="login:cloudflare"]')).toContainText('Cloudflare')
      await expect(dialog.locator('li[data-item="install"]')).toContainText('App installation')
      await expect(dialog.locator('li[data-item="subdomain"] [data-badge=after-start]')).toHaveText('Known during apply')
      await expectGutter(page)
      await shot(page, `setup-preview-${sfx}`, false)
      expect(plans).toEqual([{}])

      await dialog.getByRole('button', { name: 'Apply' }).click()
      await expect(dialog.locator('section[data-login="cloudflare"] [aria-current=step]')).toContainText('Done')
      await expect(dialog.locator('section[data-login="github"] [aria-current=step]')).toContainText('Done')
      await expect(dialog.locator('li[data-item="install"]')).toContainText('install page opened')
      await expect(dialog.locator('section[data-login="github"] h3')).toHaveText('GitHub pages')
      await expect(dialog.locator('section[data-login="github"] [data-slot=login-note]')).toHaveText('Install the Nibfin App: choose All repositories, then click Install')
      await expect(dialog.locator('section[data-login="github"] [data-slot=login-message]')).toHaveText('Finished: the read-back items show the result.')
      await expect(dialog.locator('section[data-login="cloudflare"] h3')).toHaveText('Sign in to Cloudflare')
      await expectGutter(page)
      await shot(page, `setup-result-${sfx}`, false)
      await dialog.locator('section[data-login="github"]').scrollIntoViewIfNeeded()
      await shot(page, `setup-result-steps-${sfx}`, false)
      await expectClean(w)
    })
  }
}
