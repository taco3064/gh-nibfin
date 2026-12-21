import { Badge } from '@/components/ui/badge'

import { storeListings } from '@/app/lib/store-links'

/**
 * The row under the Home hero's buttons that links Nibfin's public listings.
 * A badge shows the store's short name; its tooltip and accessible name give
 * the listing's full name.
 */
export function StoreBadges() {
  return (
    <div className="not-content flex flex-wrap items-center justify-center gap-2 text-sm text-muted-foreground min-[50rem]:justify-start" data-slot="store-badges">
      <span>Available on</span>
      {storeListings.map(({ label, name, url }) => (
        // The important text color keeps the site's link hover color off the badge.
        <Badge key={url} asChild variant="outline" className="px-3 py-1 no-underline hover:text-foreground! [a&]:hover:bg-muted">
          <a href={url} title={name} aria-label={name}>
            {label}
          </a>
        </Badge>
      ))}
    </div>
  )
}
