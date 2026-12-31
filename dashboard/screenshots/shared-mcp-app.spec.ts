import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { expect, test } from '@playwright/test'

import { app, fits, longLabels, longStation, noCollisions, noOverflow, open, themes, url } from './mcp-app-fixtures'
import { outDir } from './support'

// The cards of a station that another account shares, with a job waiting for a
// free place on it and a station name too long for one line: on a 390 px phone,
// with the English texts and with a much longer translation.

const file = fileURLToPath(new URL('../.screenshots-dist/mcp-app/dashboard.html', import.meta.url))
const table = (): Record<string, string> =>
  JSON.parse(/<script type="application\/json" id="nibfin-mcp-app-strings">([\s\S]*?)<\/script>/.exec(readFileSync(file, 'utf8'))![1])

test.use({ viewport: { width: 390, height: 900 } })

for (const theme of themes) {
  for (const translated of [false, true]) {
    const name = `${translated ? 'long' : 'english'}-${theme}`
    for (const [tool, args] of [
      ['view_person', {}],
      ['view_repo', { repo: app }],
      ['view_hosts', { org: 'acme' }],
    ] as const) {
      test(`shared station: ${tool} ${name}`, async ({ page }) => {
        const labels = translated ? { labels: longLabels(table()) } : {}
        const { frame, seen } = await open(page, tool, { ...args, ...labels }, theme, { shared: true })
        await expect(frame.locator('[data-slot="shared-places"]')).toBeVisible()
        await expect(frame.locator('[data-slot="shared-station"]')).toHaveCount(tool === 'view_hosts' ? 1 : 0)
        if (tool === 'view_hosts') await expect(frame.locator('[data-job]').filter({ hasText: longStation })).toHaveCount(1)
        await noOverflow(frame)
        await fits(page, frame)
        expect(await noCollisions(frame)).toEqual([])
        await page.screenshot({ path: `${outDir}mcp-app-shared-${tool}-${name}.png`, fullPage: true, animations: 'disabled' })
        expect(seen.errors).toEqual([])
      })
    }
    test(`shared station: Issue card ${name}`, async ({ page }) => {
      const labels = translated ? { labels: longLabels(table()) } : {}
      const { frame } = await open(page, 'view_repo', { repo: app, ...labels }, theme, { shared: true })
      await frame.locator(`[data-open-issue="${url(app, 27)}"]`).click()
      await expect(frame.locator('[data-slot="job"]').first()).toContainText(longStation)
      await noOverflow(frame)
      await fits(page, frame)
      expect(await noCollisions(frame)).toEqual([])
      await page.screenshot({ path: `${outDir}mcp-app-shared-issue-${name}.png`, fullPage: true, animations: 'disabled' })
    })
  }
}
