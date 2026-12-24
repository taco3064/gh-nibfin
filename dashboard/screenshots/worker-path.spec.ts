import { expect, test, type Page } from '@playwright/test'

import { hosts, personView, workerRepos, workerView } from './person-fixtures'
import { workerRepoView } from './repo-fixtures'
import { expectClean, expectGutter, expectNonce, prepare, shot, storageKey, widths, type Watch } from './support'

// Screenshots and checks of what status reads from nibfin-host and the
// Nibfin Worker: the Station view, a host that could not be read, a
// host without nibfin-host (onboarding), the job log dialog, the person
// view's Station tile and the repository view's three lights. Every API
// answer is a fictional mock.

const themes = ['dark', 'light'] as const
type Theme = (typeof themes)[number]

const present = () => workerView()
const unknown = () => personView({ host: hosts.machineStopped, repos: workerRepos })
const absent = () => personView({ host: hosts.absent, repos: workerRepos })

// heldReason is a held job's reason with markup and a long unbroken word.
const heldReason = `GITHUB_READ_FAILED: GET https://api.github.com/repos/acme/app/issues/101/comments?per_page=100&page=2 answered 502 <b>Bad Gateway</b> ${'x'.repeat(90)}; check GitHub's status, then redo the job`

// held is the person view whose first Issue also has a held job.
const held = () =>
  personView({
    host: hosts.busy,
    repos: workerRepos.map((r) => ({
      ...r,
      issues: r.issues.map((i) =>
        i.url.endsWith('acme/app/issues/101')
          ? { ...i, jobs: [{ stage: 'route', state: 'held', code: 'GITHUB_READ_FAILED', reason: heldReason, startedAt: new Date().toISOString(), id: '1c9f7d2f-5d2b-4a7f-8b4a-3a2c7a1dae22' }, ...(i.jobs as unknown[])] }
          : i,
      ),
    })),
  })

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
    test(`nibfin-host, host source, ${width}px ${theme}`, async ({ page }) => {
      const w = await open(page, width, theme, present())
      // The person view opens: this host has a station.
      await expect(page.locator('[data-view=person]')).toBeVisible()
      await expect(page.locator('[data-tile=station] [data-slot=station-counts]')).toContainText('3 concurrent jobs · 1 busy')
      await expectGutter(page)
      await shot(page, `worker-person-${width}-${theme}`)

      // The running job reads its Issue from the repository.
      w.repoStatus = { 'github.com/acme/app': { result: workerRepoView() } }
      await tab(page, 'Station').click()
      await expect(page.locator('[data-card=station] [data-slot=station-count]')).toHaveText('1 busy of 3')
      await expect(page.locator('[data-card=station] [data-ring]')).toHaveCount(3)
      await expect(page.locator('[data-running-job]')).toHaveCount(1)
      await expect(page.locator('[data-card=timeline] [data-slot=peak]')).toContainText('Peak 2 jobs at once')
      await expect(page.locator('[data-card=verification]')).toContainText('1 busy of 2')
      await expect(page.locator('[data-card=worker] [data-slot=queue]')).toContainText('1 of 3')
      const jobs = page.locator('[data-card=worker] [data-queue-job]')
      await expect(jobs).toHaveCount(5)
      await expect(jobs.nth(1)).toContainText('old-workstation-in-the-meeting-room · offline')
      await expect(jobs.nth(1)).toContainText('Waits for this station to come back')
      await expect(jobs.nth(4)).toContainText('A_REASON_FROM_A_LATER_WORKER')
      await expect(page.locator('[data-card=worker] [data-note=worker-diagnostic]')).toContainText('The default of 60 minutes applies.')
      await expect(page.locator('[data-card=worker] button')).toHaveCount(0)
      await expectGutter(page)
      await shot(page, `worker-runner-${width}-${theme}`)

      await page.locator('[data-running-job] [data-action=open-log]').click()
      await expect(page.locator('[data-slot=job-log]')).toContainText('step 40')
      await expect(page.locator('[data-slot=job-log]')).not.toContainText('<b>')
      await shot(page, `worker-log-${width}-${theme}`, false)
      await page.keyboard.press('Escape')
      await expectClean(w)
    })
  }

  for (const width of widths) {
    test(`nibfin-host, unreadable host, ${width}px ${theme}`, async ({ page }) => {
      const w = await open(page, width, theme, unknown())
      // An unknown host is not "no station": the person view opens.
      await expect(page.locator('[data-view=person]')).toBeVisible()
      await expect(page.locator('[data-tile=station] [data-state=unknown]')).toContainText('machine_stopped')
      await tab(page, 'Station').click()
      await expect(page.locator('[data-note=host-unknown]')).toBeVisible()
      await expect(page.locator('[data-guide=no-station]')).toHaveCount(0)
      await expect(page.locator('[data-card=station]')).toHaveCount(0)
      await expectGutter(page)
      await shot(page, `worker-runner-unknown-${width}-${theme}`)
      await expectClean(w)
    })

    test(`nibfin-host, no nibfin-host here, ${width}px ${theme}`, async ({ page }) => {
      const w = await open(page, width, theme, absent())
      // No station here: the Station view opens with setup, station add, init.
      await expect(page.locator('[data-guide=no-station]')).toBeVisible()
      await expect(page.locator('[data-guide=no-station] li')).toHaveCount(3)
      await expect(page.locator('[data-note=records-error]')).toBeVisible()
      await expectGutter(page)
      await shot(page, `worker-runner-absent-${width}-${theme}`)
      await expectClean(w)
    })

    test(`nibfin-host, held job in the run history, ${width}px ${theme}`, async ({ page }) => {
      const w = await open(page, width, theme, held())
      await page.getByRole('button', { name: /^Run history of #101 / }).click()
      const dialog = page.getByRole('dialog')
      // The reason shows below the name that holds its code, as plain text.
      await expect(dialog).toContainText('held GITHUB_READ_FAILED')
      await expect(dialog).toContainText(`Reason: ${heldReason}`)
      await expectGutter(page)
      expect(await dialog.evaluate((d) => [d, ...d.querySelectorAll('*')].every((e) => e.scrollWidth <= e.clientWidth || getComputedStyle(e).overflowX === 'visible' || e.matches('.sr-only')))).toBe(true)
      await shot(page, `worker-held-${width}-${theme}`, false)
      await expectClean(w)
    })

    test(`nibfin-host, repository view, ${width}px ${theme}`, async ({ page }) => {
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
