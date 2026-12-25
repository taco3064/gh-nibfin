import type { ImageMetadata } from 'astro'

/** One card's screenshots: the dark and the light theme. */
export interface CardImages {
  dark: ImageMetadata
  light: ImageMetadata
}

export interface InChatCardsProps {
  status: CardImages
  issue: CardImages
  delivered: CardImages
}

const cards = [
  { key: 'status', name: 'Status card', alt: 'The status card: the numbers of what you asked about, the Issues that need you and the paused ones, each group with its number, and your manual Issues.' },
  { key: 'issue', name: 'Issue card', alt: 'The Issue card: its stage, open blockers and jobs, and a waiting choice to answer.' },
  { key: 'delivered', name: 'Delivered-trend card', alt: 'The delivered-trend card: Issues delivered per day as bars stacked by repository, with the period total.' },
] as const

// The images are shown at the width they were captured at (half their pixels)
// and shrink on a narrower page.
const shown = (image: ImageMetadata) => ({ width: image.width / 2, height: image.height / 2 })

/** The three in-chat cards of the Nibfin MCP App, in the reader's theme. */
export function InChatCards(props: InChatCardsProps) {
  return (
    <figure data-slot="in-chat-cards" className="not-content my-6 flex flex-wrap items-start justify-center gap-6">
      {cards.map(({ key, name, alt }) => {
        const { dark, light } = props[key]
        return (
          <div key={key} data-card={key} className="flex w-full max-w-[375px] flex-col gap-2">
            <figcaption className="text-sm font-semibold">{name}</figcaption>
            <img
              src={dark.src}
              alt={alt}
              {...shown(dark)}
              className="hidden h-auto max-w-full rounded-lg border border-[var(--sl-color-gray-5)] dark:block"
              loading="lazy"
            />
            <img
              src={light.src}
              alt={alt}
              {...shown(light)}
              className="h-auto max-w-full rounded-lg border border-[var(--sl-color-gray-5)] dark:hidden"
              loading="lazy"
            />
          </div>
        )
      })}
    </figure>
  )
}
