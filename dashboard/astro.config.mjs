// The public documentation site: Astro and Starlight, built from src/app/ into
// the ignored dist-site/, which .github/workflows/website.yml publishes to
// GitHub Pages. It shares src/components, src/lib, src/styles, src/assets and
// public/ with the Dashboard, which vite.config.ts builds separately.
import { fileURLToPath } from 'node:url'

import { satteri } from '@astrojs/markdown-satteri'
import react from '@astrojs/react'
import starlight from '@astrojs/starlight'
import tailwindcss from '@tailwindcss/vite'
import { defineConfig, envField } from 'astro/config'

import { searchHead } from './src/app/lib/search-head.ts'
import { sentryIntegration } from './src/app/lib/sentry-integration.ts'
import { tableCards } from './src/app/lib/table-cards.ts'
import { siteDescription, siteTitle } from './src/app/llms/site.ts'

const site = process.env.WEBSITE_SITE || 'https://nibfin.com'
const base = process.env.WEBSITE_BASE || '/'
// The public live data Worker the Live page and the Home summary read.
const liveUrl = process.env.WEBSITE_LIVE_URL || 'wss://live.nibfin.com/live'
// The public Sentry DSN for browser errors (#481). Empty adds no Sentry code
// and no source maps; GITHUB_SHA names the release when it is set.
const sentryDsn = process.env.WEBSITE_SENTRY_DSN || ''
// The public Google Search Console verification code. Empty adds no
// verification tag.
const googleSiteVerification = process.env.WEBSITE_GOOGLE_SITE_VERIFICATION || ''

const origin = new URL(site)
if (!/^https?:$/.test(origin.protocol) || origin.origin !== site.replace(/\/$/, '')) {
  throw new Error('WEBSITE_SITE must be an HTTP(S) origin without a path.')
}
if (!/^\/(?:[A-Za-z0-9_-]+\/)*$/.test(base)) {
  throw new Error('WEBSITE_BASE must start and end with / and contain only path segments.')
}
if (!URL.canParse(liveUrl) || !/^wss?:$/.test(new URL(liveUrl).protocol)) {
  throw new Error('WEBSITE_LIVE_URL must be a ws: or wss: URL.')
}

export default defineConfig({
  site,
  base,
  srcDir: './src/app',
  publicDir: './public',
  outDir: './dist-site',
  output: 'static',
  trailingSlash: 'always',
  // Marks wide Markdown tables so the site can show them as cards on a phone.
  markdown: { processor: satteri({ hastPlugins: [tableCards] }) },
  env: {
    schema: {
      WEBSITE_LIVE_URL: envField.string({ context: 'client', access: 'public', default: liveUrl }),
    },
  },
  vite: {
    plugins: [tailwindcss()],
    resolve: {
      alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
    },
  },
  integrations: [
    ...sentryIntegration({ dsn: sentryDsn, release: process.env.GITHUB_SHA, siteUrl: new URL(base, site).href }),
    react(),
    starlight({
      title: siteTitle,
      description: siteDescription,
      logo: { src: './src/assets/nibfin-logo.png', alt: 'Nibfin', replacesTitle: true },
      // Search engines want a square icon with a side that is a multiple of
      // 48 px (R9.80). favicon.png stays for the Dashboard, which shares public/.
      favicon: '/favicon-144.png',
      head: [
        // Starlight writes the favicon above as rel="shortcut icon".
        { tag: 'link', attrs: { rel: 'icon', type: 'image/png', sizes: '144x144', href: `${base}favicon-144.png` } },
        { tag: 'link', attrs: { rel: 'apple-touch-icon', href: `${base}apple-touch-icon.png` } },
        ...searchHead({ site, base, googleSiteVerification }),
      ],
      locales: { root: { label: 'English', lang: 'en' } },
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/taco3064/gh-nibfin' }],
      customCss: ['./src/app/styles/site.css'],
      routeMiddleware: ['./src/app/route-data.ts', './src/app/old-anchors.ts', './src/app/structured-data.ts',
        './src/app/search-titles.ts', './src/app/breadcrumbs.ts'],
      // R9.38 and R9.66: Overview, five collapsed groups that each open on their
      // parent page, then the reference group.
      sidebar: [
        { label: 'Overview', link: '/' },
        {
          label: 'Get started',
          collapsed: true,
          items: [{ label: 'Get started', slug: 'quick-start' }, { label: 'Organizations', slug: 'organization' }],
        },
        {
          label: 'How it works',
          collapsed: true,
          items: [
            { label: 'How it works', slug: 'how-it-works' },
            { label: 'Issues and labels', slug: 'how-it-works/issues-and-labels' },
            { label: 'The stages', slug: 'how-it-works/stages' },
            { label: 'Verification', slug: 'how-it-works/verification' },
            { label: 'Security', slug: 'how-it-works/security' },
          ],
        },
        {
          label: 'Run Nibfin',
          collapsed: true,
          items: [
            { label: 'Run Nibfin', slug: 'setup' },
            { label: 'Dashboard', slug: 'setup/dashboard' },
            { label: 'Stations', slug: 'setup/stations' },
            { label: 'Repository settings', slug: 'setup/repository-settings' },
            { label: 'Teams and hosting', slug: 'setup/teams-and-hosting' },
          ],
        },
        {
          label: 'Use with Claude',
          collapsed: true,
          items: [
            { label: 'Use with Claude', slug: 'mcp' },
            { label: 'Connect', slug: 'mcp/connect' },
            { label: 'Plan work in a chat', slug: 'mcp/plan-work' },
            { label: 'Grow your helper', slug: 'mcp/grow-your-helper' },
            { label: 'Tools', slug: 'mcp/tools' },
            { label: 'Proposals', slug: 'mcp/proposals' },
          ],
        },
        {
          label: 'In practice',
          collapsed: true,
          items: [
            { label: 'In practice', slug: 'in-practice' },
            { label: 'Measured results', slug: 'measured-results' },
            { label: 'Upgrade cases', slug: 'upgrade-cases' },
            { label: 'Live', slug: 'live' },
          ],
        },
        {
          label: 'Reference',
          items: [
            { label: 'CLI commands', slug: 'cli' },
            { label: 'Extended uses', slug: 'extended-uses' },
            { label: 'FAQ', slug: 'faq' },
            { label: 'Changelog', slug: 'changelog' },
            { label: 'Privacy policy', slug: 'privacy' },
            { label: 'Support', slug: 'support' },
          ],
        },
      ],
    }),
  ],
})
