// Links of the MCP App. The view runs in a sandbox that cannot navigate, so a
// link opens through the host (ui/open-link) where the host offers it;
// otherwise the address is shown as text to copy.

// externalLink returns the http or https address of the anchor a click
// landed on, or undefined when the click was not on one.
export function externalLink(target: EventTarget | null): string | undefined {
  const a = target instanceof Element ? target.closest('a[href]') : null
  const href = a?.getAttribute('href')
  if (!href) return undefined
  try {
    const u = new URL(href, 'https://invalid.example')
    return (u.protocol === 'https:' || u.protocol === 'http:') && u.hostname !== 'invalid.example' ? u.href : undefined
  } catch {
    return undefined
  }
}
