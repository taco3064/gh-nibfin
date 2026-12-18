# Developing the Dashboard frontend

Apply this section only when the change touches the Dashboard frontend:
`dashboard/` or what it builds into `internal/dashboard/dist/`, or, in another
Nibfin repository whose own extension points here, the user-facing pages that
extension names (read `dashboard/` as that repository's page directory, and its
own screenshot script and checks in place of the ones named below). For any
other change, ignore it. It adds to the Deliver skill above and keeps the approved
Issue's scope and checks.

## Design

- Optimize for readability and a clean, uncluttered look. Lead each view with
  what the operator needs to see or do; put raw detail behind a disclosure.
- Responsive layout is required. Every changed view works from a narrow phone
  width to a wide desktop without horizontal page scroll, clipped text or
  off-screen controls.
- Prefer graphics over plain text: status badges, progress, charts and graphs
  where they carry the meaning (for example the Issue dependency graph). Keep a
  text label beside any color or animation, and respect reduced motion.
- Build from shadcn/ui components first, used directly or composed. Write a
  custom component only when the library has nothing that fits, and reuse an
  existing project component for the same behavior.
- Before designing a new layout or component, look at external references
  (well-designed web pages, the shadcn/ui examples and blocks, or an available
  design skill), learn how they solve the same problem, and adapt the good
  parts. Name the references used in your final result report.
- Use the Nibfin theme tokens (`--nf-` variables) and fonts for surfaces, text,
  borders and focus; do not hard-code colors. The only exceptions are the theme
  token source file that defines the `--nf-` values and the bindings of the
  component library's variables to those tokens. Keep text contrast at least
  4.5:1, and at least 3:1 for non-text parts that carry meaning (control
  boundaries, focus indicators, meaningful graphics), in both dark and light
  themes; decorative borders and layered surfaces are exempt. Keep visible
  keyboard focus.
- Fill a button with color only for the one primary action of a form or view
  (`--nf-accent`). Destructive actions (delete, revoke, disconnect, turn off)
  use an outline or ghost button on the surface, with only the label and icon
  in the danger color (`--nf-danger`); never fill a button or a large area with
  `--nf-danger` or another status color.

## Screenshot review before each visual commit

Every commit that changes how the Dashboard looks gets a browser review first.
The review starts with the first such commit after the project has its
screenshot script and a Playwright version pinned in `dashboard/`'s lockfile;
the Issue that creates them reviews its views once they exist.

1. In `dashboard/`, run `npm ci`, then `npx playwright install --only-shell
   chromium`. The lockfile decides the Playwright version. Leave
   `PLAYWRIGHT_BROWSERS_PATH` as Core sets it: the browser lives in Core's
   tool cache, outside the repository.
2. Run the project's screenshot script for every changed view at several
   widths, at least 375, 768, 1280 and 1920 px, in dark and light themes where
   the change affects color. The script builds, serves and stops the candidate
   itself within one foreground command (for example Playwright's `webServer`
   setting); never start a server in the background. The Issue that creates
   the script writes it that way.
3. Look at every screenshot. Check layout, wrapping, overflow, alignment,
   contrast, empty, loading and failed states, and the open state of changed
   dialogs and menus. Fix what is wrong and repeat the same captures.
4. Write screenshots to an ignored folder in the repository (for example
   `dashboard/.screenshots/`, with a narrow `.gitignore` entry); never commit
   them, and keep session proofs and tokens out of them.

In your final result report, list the views, widths and themes reviewed, what
was fixed after review, and anything not verified.

A screenshot script this change creates or modifies must build, serve and
capture successfully before you return done; if it does not, that is a defect
to fix. Only when the environment stops the review — the browser cannot be
installed or started, or an existing script this change does not touch cannot
serve the candidate on its own — judge the views from the code, still commit
the change and return done: report the exact error, say that the visual review
is unverified, and do not claim it.

## Checks

Once `dashboard/package-lock.json` exists, the repository's CI runs the
Dashboard checks on Linux and Windows with Node 24, in `dashboard/` and before
the Go steps: `npm ci`, then `npm run build`, `npm run typecheck`,
`npm run lint` and `npm test`.

These four scripts are the contract `dashboard/` keeps: the Issue that creates
`dashboard/` adds all four, and later changes keep them. `npm test` runs unit
tests only and starts no browser; the screenshot review above is separate.

Run only the checks related to your change and leave the rest to CI, whose
failure comes back to you as a `ci-failure` fix.

# Writing the public website

Apply this section only when the change touches the public website:
`dashboard/src/app/`. For any other change, ignore it. It adds to the section
above and keeps the approved Issue's scope and checks. Behavior, numbers and
rules on the website follow the Proposal; a rewrite changes wording only.

## Structure

- The sidebar shows a few top items. Each one, except Overview and the
  reference group, is a collapsible group (`collapsed: true`) whose first link
  is its parent page.
- A parent page fits on one screen, is led by a graphic or a set of cards,
  links to each child page, and is enough on its own to understand the whole.
  The reference group has no parent page.
- When a page moves or a heading changes, every old URL and `#anchor` still
  reaches its section: keep the old anchor (an explicit id) or add it to the
  site's old-anchor forwarding.

## Phone width and page length

Check these at a 390x844 viewport with every collapsible block closed.

- Tables with three or more columns, Markdown and component tables alike (the
  CLI page included), become one card per row on a phone, each cell labelled
  with its column name. No column is cut off and the page never scrolls
  sideways. Two-column tables stay tables. Code blocks are exempt.
- Diagrams switch to a vertical layout on a phone: no crossing lines, no
  overlapping labels. Prove it with the `diagram-fit` and `border-scan`
  screenshot checks; a new diagram is added to them.
- A page is at most 10 screens tall; the Home page at most 6. The CLI commands
  page and the privacy policy are exempt. When a page runs over, split it or
  move detail into a collapsible block; Home keeps every item the Proposal
  requires there (it may be collapsed, never removed). This does not loosen
  the one-screen rule for parent pages.
- The plain-text version for AI readers (`llms`, the components' `.text.ts`)
  keeps its full content whatever the layout does.

## Animations

- Write animations in CSS or SVG inside the site's own components. Add no
  animation library.
- Play only while the animation is in view and stop when it leaves. A looping
  animation has a visible pause button with a text label.
- With reduced motion, show one static frame carrying the same content.
- The screenshot script freezes each animation on one fixed frame, so
  screenshots are stable.
- An animation never changes the component's plain-text version.

## Graphics first

- Anything a diagram, table, flow or set of cards can show is not written as
  paragraphs. Reuse the site's diagram components before writing a new one.
- A child page runs: one-sentence conclusion → graphic → how to do it →
  details. Exceptions, edge cases and full field tables go in a collapsible
  block (`<details>`).

## Copy

- The first sentence of every page and section is the answer or the action the
  reader wants.
- Start headings with their most informative words ("Stations: how many jobs
  run at once", not "About stations"). Readers scan the first words of headings
  and lines.
- One idea per sentence, about 25 words at most; at most three sentences per
  paragraph. Steps are numbered: purpose, command, result.
- Explain each concept in full on one page only. Other pages say it in one
  sentence and link there.
- Version-transition notes live only in the Upgrading section and are removed
  when they expire.
- Leave out internal mechanism names (stage roles, skill details) unless the
  reader needs them to act.
- Use bold and callouts only for what is truly critical.
- Write what Nibfin guarantees, not how it does it. Do not write skill or
  prompt content, the internal judgement rules of each stage, how failures are
  classified, or the self-repair strategy. Explain the three safeguards (rules
  split by role, gates enforced by code and GitHub, the Proposal a person owns)
  by what each one guarantees.
