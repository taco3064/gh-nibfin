import type { DiagramSpec } from '@/app/components/diagram'

// The architecture figure of How it works › Security. It draws the page's own
// Architecture and Security bullets (content/docs/how-it-works/security.mdx) and adds
// nothing to them: how a repository event reaches a job container through the
// Nibfin App, the Nibfin Worker and nibfin-host, where the image comes from,
// and where the App key, the webhook secret and the job's token are. Every
// badge is a literal term of that page; architecture.test.ts checks it. Labels
// are kept short so the drawing stays small; the bullets carry the full text.
// The order of nodes and edges steers the layout: in this order no edge
// crosses a box or a label in either direction.

export const architecture: DiagramSpec = {
  groupStyle: 'frames',
  groups: [
    { id: 'person', title: 'You' },
    { id: 'github', title: 'GitHub' },
    { id: 'cloudflare', title: "Cloudflare account of Nibfin's operator" },
    { id: 'host', title: 'Your host' },
  ],
  nodes: [
    { id: 'nibfin-host', group: 'host', title: 'nibfin-host', detail: "runs the station's jobs; no inbound port" },
    { id: 'cli', group: 'person', title: 'gh nibfin', detail: 'setup, station add, init' },
    { id: 'repo', group: 'github', title: 'Repository', detail: 'Issues, branches and pull requests; no Nibfin files' },
    { id: 'dashboard', group: 'person', title: 'Dashboard', detail: 'gh nibfin dashboard, on 127.0.0.1 only' },
    {
      id: 'worker',
      group: 'cloudflare',
      title: 'Nibfin Worker',
      badges: ['App private key', 'webhook secret'],
      detail: "Run by Nibfin's operator; holds both as secrets, the queue and 24 h of Job records",
    },
    { id: 'app', group: 'github', title: 'Nibfin App', badges: ['<slug>[bot]'], detail: "The shared GitHub App, run by Nibfin's operator" },
    { id: 'image', group: 'github', title: 'GHCR image', badges: ['taco3064/nibfin'], detail: 'Attested, pinned by digest' },
    { id: 'machine', group: 'host', title: 'Podman machine', detail: 'Windows and macOS; on Linux nibfin-host runs on the host' },
    { id: 'job', group: 'host', title: 'Job container', detail: 'One per Job, in rootless Podman' },
    { id: 'login', group: 'host', title: 'Login volume', detail: "The provider CLI's own login, in a Podman volume" },
  ],
  edges: [
    { from: 'worker', to: 'nibfin-host', label: 'Jobs, short-lived tokens' },
    { from: 'nibfin-host', to: 'worker', label: 'connects out' },
    { from: 'job', to: 'repo', label: 'pushes and pull requests' },
    { from: 'cli', to: 'app', label: 'setup installs' },
    { from: 'login', to: 'job', label: 'mounted' },
    { from: 'repo', to: 'app', label: 'events' },
    { from: 'cli', to: 'nibfin-host', label: 'station add installs' },
    { from: 'app', to: 'worker', label: 'signed webhooks' },
    { from: 'cli', to: 'worker', label: 'init, station add register' },
    { from: 'nibfin-host', to: 'job', label: 'starts' },
    { from: 'machine', to: 'nibfin-host', label: 'runs it' },
    { from: 'image', to: 'job', label: 'pull by digest' },
  ],
}

// The figure's title and description, shared with the site's text version.
export const architectureCaption = {
  title: 'Where Nibfin runs',
  description: 'Your tools, GitHub, the Cloudflare account of Nibfin\'s operator and your host: repository events go through the Nibfin App and Nibfin Worker to nibfin-host, which starts the Job containers. The App private key and webhook secret are only in the Worker. The lists below say the same in text.',
}
