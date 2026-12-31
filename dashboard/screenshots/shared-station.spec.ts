import { expect, test } from '@playwright/test'

import { workerView } from './person-fixtures'
import { longStation } from './mcp-app-fixtures'
import { expectGutter, prepare, shot, storageKey, widths } from './support'
import { ago } from './worker-fixtures'

// The Station view and the person view's Station tile when another account
// shares this machine's station: a long station name, a job waiting for a free
// place in the Worker's queue and one waiting on this machine.

function sharedView() {
  // A deep copy: workerView holds fixture objects that the other specs of the
  // same run read, so changing them in place would change their pages too.
  const view = structuredClone(workerView())
  const nibfinHost = view.host.nibfinHost as unknown as Record<string, unknown>
  nibfinHost.name = longStation
  nibfinHost.waitingJobs = [{ id: '1c9f7d2f-5d2b-4a7f-8b4a-3a2c7a1dae22', repo: 'acme/app', issue: 104, stage: 'deliver', state: 'waiting', startedAt: ago(3) }]
  const worker = (view.nibfin as unknown as { workers: Record<string, unknown>[] }).workers[0]
  const count = { total: 3, busy: 1 }
  worker.queue = { ...(worker.queue as object), sharedStations: [{ name: longStation, login: 'octo-dev', shared: count, jobLimit: 5 }] }
  worker.hosts = [{ name: longStation, login: 'octo-dev', online: true, slots: { claude: 3 }, busy: 1, shared: count, jobLimit: 5, sharesPlaces: true }]
  worker.jobs = [{ repo: 'acme/app', issue: 104, stage: 'deliver', state: 'queued', waiting: 'STATION_FULL', station: longStation }]
  return view
}

for (const theme of ['dark', 'light']) {
  for (const width of [...widths, 390]) {
    test(`shared station, ${width}px ${theme}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 })
      await page.addInitScript(([k, t]) => localStorage.setItem(k, t), [storageKey, theme])
      await prepare(page, { result: sharedView() })
      await page.goto('/#proof=SCREENSHOT')
      await expect(page.locator('[data-tile=station] [data-slot=shared-places]')).toBeVisible()
      await expectGutter(page)
      await shot(page, `shared-person-${width}-${theme}`)

      await page.getByRole('tablist', { name: 'Views' }).getByRole('tab', { name: 'Station' }).click()
      await expect(page.locator('[data-card=station] [data-slot=shared-places]')).toBeVisible()
      await expect(page.locator('[data-card=station] [data-badge=jobs-waiting]')).toContainText('1 job waits')
      await expect(page.locator('[data-card=worker] [data-shared-station]')).toContainText('Job limit of the whole station: 5.')
      const tag = page.locator('[data-card=worker] [data-badge=job-station]')
      await expect(tag).toHaveText(longStation)
      // The long name wraps inside its job's row: nothing of it is cut off.
      expect(await tag.evaluate((el) => {
        const row = el.closest('[data-queue-job]')!.getBoundingClientRect()
        const box = el.getBoundingClientRect()
        return el.scrollWidth <= el.clientWidth && box.left >= row.left && box.right <= row.right
      })).toBe(true)
      await expectGutter(page)
      await shot(page, `shared-station-${width}-${theme}`)
    })
  }
}
