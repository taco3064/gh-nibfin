// The two parts of the Changelog page: the releases and the delivered Issues.
// Both are rendered when the site builds and are never hydrated, so the page
// sends no script or data of its own to the browser.

import {
  deliveredNote,
  deliveredUnavailable,
  releaseRepos,
  releasesPage,
  releasesUnavailable,
  shortRepo,
  weekTotal,
  type Changelog,
  type Release,
} from '@/app/lib/changelog'
import { Badge } from '@/components/ui/badge'

// How many releases of a repository show before the closed block of older ones.
const shown = 5

function ReleaseList({ releases }: { releases: Release[] }) {
  return (
    <ul>
      {releases.map((r) => (
        <li key={r.url}>
          <a href={r.url}>{r.version}</a> · {r.date}
          {r.prerelease && (
            <>
              {' · '}
              <Badge variant="outline">Pre-release</Badge>
            </>
          )}
          {r.verification && (
            <>
              {' · '}
              <a href={r.verification}>Verification run</a>
            </>
          )}
        </li>
      ))}
    </ul>
  )
}

export function ChangelogReleases({ changelog }: { changelog: Changelog }) {
  if (changelog.source === 'unavailable') {
    return (
      <div data-slot="changelog-releases">
        <p>{releasesUnavailable}</p>
        <ul>
          {releaseRepos.map((repo) => (
            <li key={repo}>
              <a href={releasesPage(repo)}>{shortRepo(repo)} releases</a>
            </li>
          ))}
        </ul>
      </div>
    )
  }
  return (
    <div data-slot="changelog-releases">
      {changelog.releases.map(({ repo, releases }) => (
        <div key={repo} data-repo={shortRepo(repo)}>
          <p>
            <strong>{shortRepo(repo)}</strong>
          </p>
          {releases.length === 0 ? <p>No releases.</p> : <ReleaseList releases={releases.slice(0, shown)} />}
          {releases.length > shown && (
            <details className="fold">
              <summary>Older releases ({releases.length - shown})</summary>
              <ReleaseList releases={releases.slice(shown)} />
            </details>
          )}
        </div>
      ))}
    </div>
  )
}

export function ChangelogDelivered({ changelog }: { changelog: Changelog }) {
  if (changelog.source === 'unavailable') {
    return <p data-slot="changelog-delivered">{deliveredUnavailable}</p>
  }
  return (
    <div data-slot="changelog-delivered">
      <p>{deliveredNote}</p>
      {changelog.weeks.map((week) => (
        <details className="fold" key={week.start} data-week={week.start}>
          <summary>
            {week.start} to {week.end}: {weekTotal(week)} {weekTotal(week) === 1 ? 'Issue' : 'Issues'}
          </summary>
          {week.repos.map(({ repo, issues }) => (
            <div key={repo}>
              <p>
                <strong>{shortRepo(repo)}</strong>: {issues.length}
              </p>
              {issues.length > 0 && (
                // Thousands of Issue titles would crowd the documentation out of the site's search.
                <ul data-pagefind-ignore>
                  {issues.map((i) => (
                    <li key={i.number}>
                      <a href={i.url}>#{i.number}</a> {i.title}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          ))}
        </details>
      ))}
    </div>
  )
}
