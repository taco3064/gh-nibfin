import { expect, test, type Page } from '@playwright/test'

import { hosts } from './person-fixtures'
import { expectClean, expectGutter, expectNonce, prepare, shot, storageKey, widths, type Watch } from './support'
import { ago, hostSource, nibfinHost, workerRepoView, workerURL, workerView } from './worker-fixtures'

// Screenshots and checks of status's Worker path (#560): the Runner view
// from nibfin-host and the Nibfin Worker, a host that could not be read, a
// host without nibfin-host (onboarding), the job log dialog, the person
// view's Runners tile and the repository view's three lights. Every API
// answer is a fictional mock.

const themes = ['dark', 'light'] as const
type Theme = (typeof themes)[number]

const stopped = { code: 'machine_stopped', message: 'podman machine nibfin-dev is stopped; status does not start it; start it (podman machine start) to see nibfin-host' }

const gistSource = (host: 'absent' | 'unknown') => ({
  path: 'worker',
  source: 'gist',
  host,
  ...(host === 'unknown' ? { hostError: stopped } : {}),
  note:
    host === 'absent'
      ? "this machine has no nibfin-host yet; run gh nibfin runner add to see the job records, the queued and running jobs and the Worker's diagnostics"
      : `this machine's nibfin-host could not be read: ${stopped.message}; the Nibfin job records and queue details need it`,
  workers: [
    {
      url: workerURL,
      owner: 'acme',
      ownerType: 'Organization',
      queue: { queued: 0, running: 0, hostsOnline: 1, hostsTotal: 1 },
      statusError: { code: host === 'absent' ? 'host_missing' : 'machine_stopped', message: 'the Nibfin job records need this machine’s nibfin-host' },
      repos: [{ repo: 'acme/app', by: 'octo-dev', at: ago(10_000), worker: workerURL }],
    },
  ],
})

const present = () => workerView(hostSource, { ...hosts.complete, runners: { runners: [] }, nibfinHost })
const unknown = () =>
  workerView(gistSource('unknown'), {
    ...hosts.machineStopped,
    runners: { runners: [] },
    nibfinHost: { installed: null, slots: [], jobs: [], error: stopped },
  })
const absent = () => workerView(gistSource('absent'), { ...hosts.complete, runners: { runners: [] }, nibfinHost: { installed: false, slots: [], jobs: [] } })

async function open(page: Page, width: number, theme: Theme, result: unknown): Promise<Watch> {
  await page.setViewportSize({ width, height: 900 })
  await page.addInitScript(([k, t]) => localStorage.setItem(k, t), [storageKey, theme])
  const w = await prepare(page, { result })
  await page.route('**/api/job-log*', (route) => {
    expect(route.request().headers()['x-nibfin-session']).toBe('SCREENSHOTSESSION')
    const lines = Array.from({ length: 40 }, (_, i) => `[2026-12-01T10:${String(i).padStart(2, '0')}:00Z] step ${i + 1}: <run> agent output with a very long line that has to wrap on a narrow phone screen ${'x'.repeat(i % 3 ? 10 : 90)}`)
    return route.fulfill({ contentType: 'text/plain; charset=utf-8', body: lines.join('\n') + '\n' })
  })
  const res = await page.goto('/#proof=SCREENSHOT')
  await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
  await expectNonce(page, res)
  await expect(page.locator('[data-content] > *').first()).toBeVisible()
  await page.evaluate(() => document.fonts.ready.then(() => undefined))
  return w
}

const tab = (page: Page, name: string) => page.getByRole('tablist', { name: 'Views' }).getByRole('tab', { name })

// The host source, with the Worker's job list, is also checked on a 390 px
// phone.
for (const theme of themes) {
  for (const width of [...widths, 390]) {
    test(`Worker path, host source, ${width}px ${theme}`, async ({ page }) => {
      const w = await open(page, width, theme, present())
      // The person view opens: this host has Runners.
      await expect(page.locator('[data-view=person]')).toBeVisible()
      await expect(page.locator('[data-tile=runners] [data-slot=runner-counts]')).toContainText('3 online')
      await expectGutter(page)
      await shot(page, `worker-person-${width}-${theme}`)
      expect(w.activityReads + w.activityCurrentReads).toBe(0)

      await tab(page, 'Runners').click()
      await expect(page.locator('[data-slot-card="claude-1"]')).toHaveAttribute('data-state', 'busy')
      await expect(page.locator('[data-card=timeline] [data-lane]')).toHaveCount(2)
      const jobs = page.locator('[data-card=worker] [data-queue-job]')
      await expect(jobs).toHaveCount(5)
      await expect(jobs.nth(1)).toContainText('old-workstation-in-the-meeting-room · offline')
      await expect(jobs.nth(1)).toContainText('Waits for this host to come back')
      await expect(jobs.nth(4)).toContainText('A_REASON_FROM_A_LATER_WORKER')
      await expect(page.locator('[data-card=worker] [data-note=worker-diagnostic]')).toContainText('The default of 60 minutes applies.')
      await expect(page.locator('[data-card=worker] button')).toHaveCount(0)
      await expectGutter(page)
      await shot(page, `worker-runner-${width}-${theme}`)

      await page.locator('[data-slot-card="claude-1"] [data-action=open-log]').click()
      await expect(page.locator('[data-slot=job-log]')).toContainText('step 40')
      await expect(page.locator('[data-slot=job-log]')).not.toContainText('<b>')
      await shot(page, `worker-log-${width}-${theme}`, false)
      await page.keyboard.press('Escape')
      expect(w.activityReads + w.activityCurrentReads).toBe(0)
      await expectClean(w)
    })
  }

  for (const width of widths) {
    test(`Worker path, unreadable host, ${width}px ${theme}`, async ({ page }) => {
      const w = await open(page, width, theme, unknown())
      // An unknown host is not "no Runner": the person view opens.
      await expect(page.locator('[data-view=person]')).toBeVisible()
      await expect(page.locator('[data-tile=runners] [data-state=unknown]')).toContainText('machine_stopped')
      await tab(page, 'Runners').click()
      await expect(page.locator('[data-note=host-unknown]')).toBeVisible()
      await expect(page.locator('[data-guide=no-runner]')).toHaveCount(0)
      await expect(page.locator('[data-slot-card]')).toHaveCount(0)
      await expectGutter(page)
      await shot(page, `worker-runner-unknown-${width}-${theme}`)
      await expectClean(w)
    })

    test(`Worker path, no nibfin-host here, ${width}px ${theme}`, async ({ page }) => {
      const w = await open(page, width, theme, absent())
      // No Runner here: the Runner view opens with setup, runner add, init.
      await expect(page.locator('[data-guide=no-runner]')).toBeVisible()
      await expect(page.locator('[data-guide=no-runner] li')).toHaveCount(3)
      await expect(page.locator('[data-note=records-error]')).toBeVisible()
      await expectGutter(page)
      await shot(page, `worker-runner-absent-${width}-${theme}`)
      await expectClean(w)
    })

    test(`Worker path, repository view, ${width}px ${theme}`, async ({ page }) => {
      const w = await open(page, width, theme, present())
      w.repoStatus = {
        'github.com/acme/app': {
          result: workerRepoView(),
        },
      }
      await tab(page, 'Repositories').click()
      await page.locator('[data-view=repo] [data-slot=picker] [data-repo-entry="acme/app"]').click()
      await expect(page.locator('[data-slot=registered]')).toHaveAttribute('data-registered', 'yes')
      await expect(page.locator('[data-slot=health] section')).toHaveCount(3)
      await expect(page.locator('[data-slot=repo-actions] [data-action]')).toHaveCount(1)
      await expectGutter(page)
      await shot(page, `worker-repo-${width}-${theme}`)
      await expectClean(w)
    })
  }
}
