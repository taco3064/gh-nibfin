import type { DiagramSpec } from '@/app/components/diagram'

// What a station is, as one picture: nibfin-host on your machine runs the
// station's concurrent jobs and its verification jobs inside the machine's
// resource budget, and only connects out to the Nibfin Worker, which holds
// the queue. It says nothing the Stations page text does not say.
export const stationDiagram: DiagramSpec = {
  groupStyle: 'frames',
  groups: [
    { id: 'machine', title: 'Your machine: one resource budget' },
    { id: 'cloud', title: 'Outside your machine' },
  ],
  nodes: [
    { id: 'host', group: 'machine', title: 'nibfin-host', detail: 'The station; Jobs run in Podman containers', badges: ['no inbound port'] },
    { id: 'jobs', group: 'machine', title: 'Concurrent jobs', detail: "Agent Jobs, shared by the station's providers" },
    { id: 'verification', group: 'machine', title: 'Verification jobs', detail: 'Apart from the concurrent jobs; no agent' },
    { id: 'worker', group: 'cloud', title: 'Nibfin Worker', detail: 'Holds the queue of Jobs' },
  ],
  edges: [
    { from: 'host', to: 'worker', label: 'connects out' },
    { from: 'worker', to: 'host', label: 'sends Jobs' },
    { from: 'host', to: 'jobs', label: 'runs' },
    { from: 'host', to: 'verification', label: 'runs' },
  ],
}

// The figure's title and description, shared with the site's text version.
export const stationCaption = {
  title: 'A station',
  description: 'nibfin-host on your machine runs the concurrent jobs and the verification jobs within one resource budget, and only connects out to the Nibfin Worker, which holds the queue.',
}
