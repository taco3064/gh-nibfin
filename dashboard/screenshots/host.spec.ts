import { readFileSync } from 'node:fs'

import { expect, test, type Page } from '@playwright/test'

import { workerView } from './person-fixtures'
import { workerRepoView } from './repo-fixtures'
import { expectClean, expectGutter, expectNonce, fulfillPlanStream, prepare, shot, storageKey, widths } from './support'

// Screenshots and checks of hosting in the Station view: the Worker card's
// registration code, station list and revoke commands, and connecting this
// host to another installation. The command schema is the CLI's own reference;
// every other API answer is a fictional mock.

const themes = ['dark', 'light'] as const

const commands = JSON.parse(readFileSync(new URL('../src/app/data/commands.json', import.meta.url), 'utf8')) as unknown[]

const workerURL = 'https://nibfin.example.workers.dev/installations/1001'
const code = '1001.nibfinreg_FICTIONAL0000000000000000000000000000000000'
const expires = '2026-12-08T12:00:00.000Z'

const step = { id: 'host-code', action: 'create registration code', target: workerURL, detail: 'one-time, valid for one hour; it is shown once and gh nibfin stores it nowhere', current: 'none', next: 'created', noChange: false, afterStart: false }
const check = (id: string, action: string, target: string, state: string) => ({ id, action, target, confirmed: true, state })

const hosts = [
  ['1001:octo-laptop-9f8e7d6c', 'octo-dev, gh, online, created 2026-11-30T09:00:00.000Z'],
  ['1001:rented-verification-box-in-another-datacenter-4f2a9c1d', 'octo-dev, code, offline, created 2026-12-08T10:00:00.000Z'],
] as const

async function open(page: Page, width: number, theme: (typeof themes)[number]) {
  await page.setViewportSize({ width, height: 900 })
  await page.addInitScript(([k, t]) => localStorage.setItem(k, t), [storageKey, theme])
  const w = await prepare(page, { result: workerView() })
  // The busy slot reads its Issue from the repository.
  w.repoStatus = { 'github.com/acme/app': { result: workerRepoView() } }
  const plans: [string, unknown][] = []
  await page.route('**/api/commands', (route) => route.fulfill({ json: { commands } }))
  await page.route('**/api/commands/*/plan/stream', (route) => {
    const api = new URL(route.request().url()).pathname.split('/')[3]
    plans.push([api, route.request().postDataJSON()])
    if (api === 'station-list') {
      const steps = hosts.map(([id]) => ({ id: `host:${id}`, action: 'read host', target: id, noChange: false, afterStart: false }))
      return fulfillPlanStream(route, {
        plan: { operation: 'station list', steps, confirm: false, readOnly: true },
        result: { items: hosts.map(([id, state]) => check(`host:${id}`, 'read host', id, state)), notes: [] },
      })
    }
    return fulfillPlanStream(route, { id: 'PLANCODE', plan: { operation: 'station code', steps: [step], confirm: true, readOnly: false } })
  })
  await page.route('**/api/plans/PLANCODE/apply', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/x-ndjson',
      body:
        JSON.stringify({
          event: 'result',
          result: {
            items: [check('host-code', step.action, workerURL, `created, expires ${expires}`)],
            notes: [`Registration code (one-time, expires ${expires}): ${code}`, `On the hosting operator's machine: gh nibfin station add <claude|codex> --code ${code}`],
          },
        }) + '\n',
    }),
  )
  const res = await page.goto('/#proof=SCREENSHOT')
  await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
  await expectNonce(page, res)
  await page.getByRole('tablist', { name: 'Views' }).getByRole('tab', { name: 'Station' }).click()
  await page.evaluate(() => document.fonts.ready.then(() => undefined))
  return { w, plans }
}

for (const width of widths) {
  for (const theme of themes) {
    test(`hosting from the Station view at ${width}px, ${theme}`, async ({ page }) => {
      const { w, plans } = await open(page, width, theme)
      const sfx = `${theme}-${width}`
      const card = page.locator('[data-card=worker]')
      await expect(card.locator('[data-slot=host-commands] button')).toHaveCount(3)
      await expect(page.locator('[data-card=host] [data-slot=host-installation]')).toBeVisible()
      await expectGutter(page)
      await shot(page, `host-view-${sfx}`)

      const dialog = page.getByRole('dialog')
      await card.getByRole('button', { name: 'Registration code…' }).click()
      await expect(dialog.getByLabel(/org/)).toHaveValue('acme')
      await dialog.getByRole('button', { name: 'Preview' }).click()
      await expect(dialog.locator('li[data-item="host-code"]')).toContainText(workerURL)
      await shot(page, `host-code-preview-${sfx}`, false)
      await dialog.getByRole('button', { name: 'Apply' }).click()
      await expect(dialog).toContainText(code)
      await expectGutter(page)
      await shot(page, `host-code-result-${sfx}`, false)
      await page.keyboard.press('Escape')

      await card.getByRole('button', { name: 'Stations…' }).click()
      await dialog.getByRole('button', { name: 'Preview' }).click()
      await expect(dialog.locator('li[data-item]')).toHaveCount(2)
      await expectGutter(page)
      await shot(page, `host-list-${sfx}`, false)
      await page.keyboard.press('Escape')

      await card.getByRole('button', { name: 'Revoke station…' }).click()
      await expect(dialog.getByLabel(/station/).first()).toBeEditable()
      await expectGutter(page)
      await shot(page, `host-revoke-form-${sfx}`, false)
      await page.keyboard.press('Escape')

      await page.locator('[data-slot=host-installation]').click()
      await expect(dialog.getByLabel(/code/).first()).toBeEditable()
      await expectGutter(page)
      await shot(page, `host-installation-form-${sfx}`, false)
      expect(plans).toEqual([
        ['station-code', { org: 'acme' }],
        ['station-list', { org: 'acme' }],
      ])
      await expectClean(w)
    })
  }
}
