// The one value the Changelog page shows, read while the site builds. Only
// changelog.mdx imports it. WEBSITE_GITHUB_TOKEN is read from the build's
// environment, never through import.meta.env, so it cannot reach the output.

import type { Changelog } from '@/app/lib/changelog'
import { sampleChangelog } from '@/app/lib/changelog-sample'
import { readChangelog } from '@/app/lib/changelog-source'

const token = process.env.WEBSITE_GITHUB_TOKEN?.trim()

export const changelog: Changelog = token ? await readChangelog(token, new Date(), fetch) : sampleChangelog
