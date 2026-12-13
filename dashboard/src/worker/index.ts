// The public live data Worker: GET /live with a WebSocket upgrade connects
// to the one Durable Object, which polls GitHub with the read-only token
// and the shared Nibfin Worker (NIBFIN_WORKER_URL, without a credential),
// and pushes the same data to every page. The token stays in env.

import { DurableObject } from 'cloudflare:workers'

import { createGitHub, requestBudget } from './github'
import { createHub, type Store } from './hub'
import { ownerReader } from './owner'
import { readApps, type State } from './state'

export interface Env {
  LIVE: DurableObjectNamespace<Live>
  GITHUB_TOKEN?: string
  // NIBFIN_WORKER_URL is the shared Nibfin Worker, a Worker secret so it
  // is not kept in the repository and survives deploys.
  NIBFIN_WORKER_URL?: string
  // NIBFIN_APP and PLUS_APP are the slugs of the two GitHub Apps the
  // self-found failure counts read, vars in wrangler.jsonc.
  NIBFIN_APP?: string
  PLUS_APP?: string
}

export class Live extends DurableObject<Env> {
  private hub() {
    const ctx = this.ctx
    const store: Store = {
      load: () => ctx.storage.get<State>('state'),
      save: (state) => ctx.storage.put('state', state),
      sockets: () => ctx.getWebSockets(),
      getAlarm: () => ctx.storage.getAlarm(),
      setAlarm: (ms) => ctx.storage.setAlarm(ms),
    }
    return createHub({
      store,
      // The shared Worker's read takes one subrequest of the check's budget.
      github: () => createGitHub({ token: this.env.GITHUB_TOKEN, fetch: (input, init) => fetch(input, init), budget: requestBudget - 1 }),
      owner: ownerReader(this.env.NIBFIN_WORKER_URL, (input, init) => fetch(input, init)),
      apps: readApps(this.env.NIBFIN_APP, this.env.PLUS_APP),
      now: () => Date.now(),
    })
  }

  async fetch(): Promise<Response> {
    const { 0: client, 1: server } = new WebSocketPair()
    this.ctx.acceptWebSocket(server)
    await this.hub().connect(server)
    return new Response(null, { status: 101, webSocket: client })
  }

  async alarm(): Promise<void> {
    await this.hub().alarm()
  }

  // Pages send nothing the Worker reads.
  webSocketMessage(): void {}

  // The runtime completes the close handshake itself.
  webSocketClose(): void {}
}

export default {
  async fetch(request, env): Promise<Response> {
    const url = new URL(request.url)
    if (url.pathname !== '/live') return new Response('not found', { status: 404 })
    if (request.method !== 'GET' || request.headers.get('Upgrade')?.toLowerCase() !== 'websocket') {
      return new Response('this endpoint needs a WebSocket upgrade', { status: 426, headers: { Upgrade: 'websocket' } })
    }
    return env.LIVE.getByName('live').fetch(request)
  },
} satisfies ExportedHandler<Env>
