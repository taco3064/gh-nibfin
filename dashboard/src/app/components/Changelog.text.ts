// The Changelog page's text version: the releases, and the delivered Issues as
// weekly counts per repository. It names no single Issue, so llms-full.txt does
// not grow with the number of delivered Issues.

import {
  deliveredNote,
  deliveredUnavailable,
  releaseRepos,
  releasesPage,
  releasesUnavailable,
  shortRepo,
  type Changelog,
  type Release,
} from '@/app/lib/changelog'
import { link, list, paragraph, serialize, strong, table, type Inline } from '@/app/llms/md'
import type { TextContext } from '@/app/llms/equivalents'
import { repos } from '@/worker/state'

interface Props {
  changelog: Changelog
}

const releaseLine = (r: Release): Inline => [
  link(r.version, r.url),
  ` · ${r.date}`,
  ...(r.prerelease ? [' · Pre-release'] : []),
  ...(r.verification ? [' · ', link('Verification run', r.verification)] : []),
]

export function changelogReleasesText({ changelog }: Props): string {
  if (changelog.source === 'unavailable') {
    return serialize([paragraph(releasesUnavailable), list(releaseRepos.map((repo) => [link(`${shortRepo(repo)} releases`, releasesPage(repo))]))])
  }
  return serialize(
    changelog.releases.flatMap(({ repo, releases }) => [
      paragraph(strong(shortRepo(repo))),
      releases.length === 0 ? paragraph('No releases.') : list(releases.map(releaseLine)),
    ]),
  )
}

export function changelogDeliveredText({ changelog }: Props, { pageUrl }: TextContext): string {
  // A failed read lists no Issue anywhere, so its link only names the page.
  if (changelog.source === 'unavailable') {
    return serialize([paragraph(deliveredUnavailable), paragraph(link('Changelog page', pageUrl))])
  }
  return serialize([
    paragraph(deliveredNote),
    table(
      ['Week', ...repos.map(shortRepo)],
      changelog.weeks.map((w) => [`${w.start} to ${w.end}`, ...w.repos.map((r) => String(r.issues.length))]),
    ),
    paragraph(link('Every delivered Issue is listed on the Changelog page.', pageUrl)),
  ])
}
