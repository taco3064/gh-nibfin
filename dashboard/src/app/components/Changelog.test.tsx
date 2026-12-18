import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { sampleChangelog } from '@/app/lib/changelog-sample'

import { ChangelogDelivered, ChangelogReleases } from './Changelog'
import { changelogDeliveredText, changelogReleasesText } from './Changelog.text'

const context = { pageUrl: 'https://example.com/changelog/' }
const unavailable = { source: 'unavailable' } as const

if (sampleChangelog.source === 'unavailable') throw new Error('the sample holds data')
const titles = sampleChangelog.weeks.flatMap((w) => w.repos.flatMap((r) => r.issues.map((i) => i.title)))

describe('Changelog', () => {
  it('shows the newest five releases and closes the older ones', () => {
    const html = renderToStaticMarkup(<ChangelogReleases changelog={sampleChangelog} />)
    const [first, older] = html.split('<details class="fold">')
    expect(first).toContain('v0.3.0')
    expect(first).not.toContain('v0.2.0')
    expect(older).toContain('Older releases (2)')
    expect(older).toContain('v0.1.0')
    expect(html).toContain('Pre-release')
  })

  it('lists every delivered Issue in closed weeks, out of the site search', () => {
    const html = renderToStaticMarkup(<ChangelogDelivered changelog={sampleChangelog} />)
    expect(html.match(/<details class="fold"/g)).toHaveLength(8)
    expect(html).not.toContain('<details open')
    for (const title of titles) expect(html).toContain(title)
    expect(html.match(/<ul/g)).toHaveLength(html.match(/<ul data-pagefind-ignore/g)!.length)
  })

  it('counts Issues per week in the text version, naming none', () => {
    const text = changelogDeliveredText({ changelog: sampleChangelog }, context)
    expect(text).toContain('| Week')
    expect(text).toMatch(/\| 2026-03-16 to 2026-03-22 \|\s*1\s*\|\s*1\s*\|\s*1\s*\|\s*0\s*\|/)
    expect(text).toContain(context.pageUrl)
    for (const title of titles) expect(text).not.toContain(title)
    expect(text).not.toContain('/issues/')
    const releases = changelogReleasesText({ changelog: sampleChangelog })
    expect(releases).toContain('v0.1.0')
    expect(releases).toContain('[Verification run](https://github.com/taco3064/nibfin-e2e/actions/runs/7000)')
  })

  it('links to GitHub Releases, with no list, when the read failed', () => {
    const html = renderToStaticMarkup(
      <>
        <ChangelogReleases changelog={unavailable} />
        <ChangelogDelivered changelog={unavailable} />
      </>,
    )
    const text = `${changelogReleasesText({ changelog: unavailable })}\n${changelogDeliveredText({ changelog: unavailable }, context)}`
    for (const out of [html, text]) {
      expect(out).toContain('https://github.com/taco3064/gh-nibfin/releases')
      expect(out).toContain('https://github.com/taco3064/nibfin-core/releases')
      expect(out).toContain('The list of delivered Issues could not be read for this build.')
    }
    expect(html).not.toContain('<details')
    expect(text).not.toContain('| Week')
    expect(text).toContain(`[Changelog page](${context.pageUrl})`)
    expect(text).not.toContain('Every delivered Issue is listed')
  })
})
