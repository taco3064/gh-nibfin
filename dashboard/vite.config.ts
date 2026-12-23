/// <reference types="vitest/config" />
import { readdirSync, readFileSync, rmSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { viteSingleFile } from 'vite-plugin-singlefile'
import { defineConfig, type Plugin } from 'vite'

import { buildCardStrings } from './src/lib/card-strings.ts'
import { contractVersion } from './src/mcp-app/contract.ts'

// The Go server embeds this folder. Its committed .gitignore keeps the folder
// in Git without a build, so it must survive every build.
const outDir = fileURLToPath(new URL('../internal/dashboard/dist', import.meta.url))

// The screenshot harness builds here, never into outDir, so no product
// binary embeds it. The Go server reads it only with -tags dashboardscreenshots.
const screenshotsDir = fileURLToPath(new URL('./.screenshots-dist', import.meta.url))

// The site build (astro build) empties and fills this folder; the MCP App
// build writes its one file into it afterwards, to be published at
// <site>/mcp-app/dashboard.html.
const siteDir = fileURLToPath(new URL('./dist-site', import.meta.url))

// The server replaces this placeholder with a fresh nonce per response; see
// noncePlaceholder in internal/dashboard/assets.go.
const cspNonce = 'NIBFIN_CSP_NONCE'

// cleanDist empties outDir like Vite's emptyOutDir, but keeps .gitignore.
function cleanDist(): Plugin {
  return {
    name: 'nibfin-clean-dist',
    apply: 'build',
    buildStart() {
      for (const entry of readdirSync(outDir)) {
        if (entry !== '.gitignore') rmSync(`${outDir}/${entry}`, { recursive: true, force: true })
      }
    },
  }
}

// contractTag writes the MCP App's contract version into the file's head, so
// the Worker can read it without running the file (contract.ts).
function contractTag(): Plugin {
  return {
    name: 'nibfin-mcp-app-contract',
    transformIndexHtml: () => [
      { tag: 'meta', attrs: { name: 'nibfin-mcp-app-contract', content: String(contractVersion) }, injectTo: 'head' },
    ],
  }
}

// stringsTag writes the string table of the in-chat cards into the file's head
// as one JSON object of key to English text, so the Worker can answer it
// through its `card_text` tool from the file it already fetches; its tool
// descriptions do not list the strings. The table is built here from the same
// module the view reads, so a new string is published with no other change.
// The `<` of every text is written as \u003c, so no text can close the tag;
// parsing the content gives the table.
function stringsTag(): Plugin {
  const commands = JSON.parse(readFileSync(fileURLToPath(new URL('./src/app/data/commands.json', import.meta.url)), 'utf8'))
  return {
    name: 'nibfin-mcp-app-strings',
    transformIndexHtml: () => [
      {
        tag: 'script',
        attrs: { type: 'application/json', id: 'nibfin-mcp-app-strings' },
        children: JSON.stringify(buildCardStrings(commands)).replaceAll('<', '\\u003c'),
        injectTo: 'head',
      },
    ],
  }
}

export default defineConfig(({ mode }) => {
  // The MCP App: one self-contained HTML file for Claude, built apart from the
  // Dashboard. It is never embedded by the Go binary.
  if (mode === 'mcp-app' || mode === 'mcp-app-screenshots') {
    return {
      plugins: [react(), tailwindcss(), viteSingleFile(), contractTag(), stringsTag()],
      resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
      build: {
        // The screenshots variant writes next to the harness host page.
        outDir: mode === 'mcp-app' ? siteDir : screenshotsDir,
        emptyOutDir: false,
        rollupOptions: { input: fileURLToPath(new URL('./mcp-app/dashboard.html', import.meta.url)) },
      },
    }
  }
  const screenshots = mode === 'screenshots'
  return {
    plugins: [react(), tailwindcss(), ...(screenshots ? [] : [cleanDist()])],
    resolve: {
      alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
    },
    html: { cspNonce },
    build: screenshots
      ? {
          outDir: screenshotsDir,
          emptyOutDir: true,
          rollupOptions: {
            input: {
              index: fileURLToPath(new URL('./index.html', import.meta.url)),
              screenshots: fileURLToPath(new URL('./screenshots.html', import.meta.url)),
              operation: fileURLToPath(new URL('./operation.html', import.meta.url)),
              mcpHost: fileURLToPath(new URL('./mcp-host.html', import.meta.url)),
              diagram: fileURLToPath(new URL('./diagram.html', import.meta.url)),
            },
          },
        }
      : { outDir, emptyOutDir: false },
    test: {
      include: ['src/**/*.test.{ts,tsx}'],
      environment: 'node',
      coverage: {
        enabled: true,
        provider: 'v8',
        include: ['src/**/*.{ts,tsx}'],
        exclude: ['src/components/ui/**', 'src/**/*.test.{ts,tsx}', 'src/**/*.d.ts'],
        reporter: ['text', 'text-summary'],
        // Proposal R8.25, Issue #518: 80%, or the first measurement (lines 65.2%,
        // functions 58.59%, branches 54.94%) rounded down to 5% when lower.
        thresholds: { lines: 65, functions: 55, branches: 50 },
      },
    },
  }
})
