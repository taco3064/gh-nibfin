// Renders a docs page's content to HTML for the text version: the same render
// as the page's, with every React component replaced by its text equivalent.
// No React component runs, so the live ones never open a connection.

import mdxRenderer from '@astrojs/mdx/server.js'
import { experimental_AstroContainer as AstroContainer } from 'astro/container'
import type { AstroComponentFactory } from 'astro/runtime/server/index.js'

import { equivalents, type Equivalent } from './equivalents'
import { textAttribute } from './md'

const escapeAttribute = (value: string) => value.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/\r/g, '&#13;')

// isReactComponent is a plain function that neither MDX nor Astro made, which
// render their own components.
function isReactComponent(component: unknown): boolean {
  if (typeof component !== 'function') return false
  const marked = component as unknown as Record<PropertyKey, unknown>
  return !marked[Symbol.for('mdx-component')] && !marked.isAstroComponentFactory
}

export type RenderPage = (content: AstroComponentFactory, pageUrl: string, locals: App.Locals) => Promise<string>

export async function createPageRenderer(): Promise<RenderPage> {
  const byComponent = new Map<unknown, Equivalent['text']>(Object.values(equivalents).map((e) => [e.component, e.text]))
  // The page being rendered; pages are rendered one after another.
  let current = ''
  const container = await AstroContainer.create()
  container.addServerRenderer({ renderer: mdxRenderer })
  container.addServerRenderer({
    renderer: {
      // The name a hydrated component's client directive looks for.
      name: '@astrojs/react',
      check: async (component: unknown) => isReactComponent(component),
      renderToStaticMarkup: async (component: unknown, props: Parameters<Equivalent['text']>[0]) => {
        const text = byComponent.get(component)
        if (!text) {
          const name = (component as { name?: string }).name || 'unnamed'
          throw new Error(`llms-full.txt: the component ${name} on ${current} has no text equivalent in src/app/llms/equivalents.ts`)
        }
        return { html: `<div ${textAttribute}="${escapeAttribute(text(props, { pageUrl: current }))}"></div>` }
      },
    },
  })
  return async (content, pageUrl, locals) => {
    current = pageUrl
    return container.renderToString(content, { locals })
  }
}
