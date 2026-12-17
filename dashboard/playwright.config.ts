import { defineConfig, devices } from '@playwright/test'

// npm run screenshots builds the UI and the Issue element harness into
// .screenshots-dist/ and the site into dist-site/. This then starts the real
// Go server with the dashboardscreenshots tag, which serves that build, and
// Vite's preview of the site under its base path, both in the foreground,
// captures the pages and stops both servers. (astro preview would detach.)
const port = 4790
const sitePort = 4791
const siteBase = '/gh-nibfin/'
// site.spec.ts and the site-<group>.spec.ts files run against the site preview.
const siteSpec = /site(-[a-z-]+)?\.spec\.ts$/
// mcp-app.spec.ts runs the built MCP App file in a harness host page, which
// Vite's preview serves from .screenshots-dist/ (no Go server: the file is not
// part of the Dashboard).
const mcpPort = 4792
const mcpSpec = /mcp-app\.spec\.ts$/
// docs.spec.ts writes the website's tracked Dashboard images; only npm run
// docs-screenshots runs it.
const docsSpec = /docs\.spec\.ts$/
// docs-cards.spec.ts writes the website's tracked card images from the MCP App
// harness; only npm run docs-screenshots runs it, against the MCP preview.
const cardsSpec = /docs-cards\.spec\.ts$/

export default defineConfig({
  testDir: './screenshots',
  outputDir: './test-results',
  reporter: 'list',
  workers: 1,
  forbidOnly: true,
  use: {
    ...devices['Desktop Chrome'],
    baseURL: `http://127.0.0.1:${port}`,
    headless: true,
    colorScheme: 'light',
  },
  projects: [
    { name: 'chromium', testIgnore: [siteSpec, docsSpec, mcpSpec, cardsSpec] },
    { name: 'mcp-app', testMatch: mcpSpec, use: { baseURL: `http://127.0.0.1:${mcpPort}` } },
    { name: 'docs', testMatch: docsSpec },
    { name: 'docs-cards', testMatch: cardsSpec, use: { baseURL: `http://127.0.0.1:${mcpPort}` } },
    { name: 'site', testMatch: siteSpec, use: { baseURL: `http://127.0.0.1:${sitePort}${siteBase}` } },
  ],
  webServer: [
    {
      command: `go run -tags dashboardscreenshots . dashboard --no-browser --port ${port}`,
      cwd: '..',
      url: `http://127.0.0.1:${port}/`,
      reuseExistingServer: false,
      timeout: 180_000,
      // The server prints its real session URL; keep it out of the output.
      stdout: 'ignore',
      stderr: 'pipe',
    },
    {
      command: `npx vite preview --outDir .screenshots-dist --base / --port ${mcpPort} --strictPort --host 127.0.0.1`,
      url: `http://127.0.0.1:${mcpPort}/mcp-host.html`,
      reuseExistingServer: false,
      timeout: 60_000,
      stdout: 'ignore',
      stderr: 'pipe',
    },
    {
      command: `npx vite preview --outDir dist-site --base ${siteBase} --port ${sitePort} --strictPort --host 127.0.0.1`,
      url: `http://127.0.0.1:${sitePort}${siteBase}`,
      reuseExistingServer: false,
      timeout: 60_000,
      stdout: 'ignore',
      stderr: 'pipe',
    },
  ],
})
