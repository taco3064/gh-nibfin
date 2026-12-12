// Pure logic of the repository view's dependency graph (#353): the nodes and
// edges from the status data, the search and filters that keep the blockers
// of what is shown as context, and a layered layout. Edges are stored from a
// dependent Issue to its blocker and drawn from the blocker to the dependent,
// in execution order. Stages come from labels only (stageOf);
// nothing here derives a stage from the graph.

import dagre from '@dagrejs/dagre'

import { blockersView, repairLook, stageLabels, stageOf, type Stage } from '@/lib/issue'
import { ownerRepo, type Blocker, type RepoView, type StatusIssue } from '@/lib/status'

export type GraphNode =
  | { kind: 'issue'; key: string; repo: string; number: number; issue: StatusIssue }
  // blocker is an Issue outside the listed ones: closed, in another
  // repository or otherwise not listed. Only its reference was read.
  | { kind: 'blocker'; key: string; repo: string; number: number; blocker: Blocker }

export interface GraphEdge {
  // from is the dependent's key, to the blocker's.
  from: string
  to: string
  closed: boolean
}

export interface Graph {
  // repo is the OWNER/REPO of the listed Issues.
  repo: string
  // nodes keeps the listed Issues first, in the data's order, then the
  // blockers in the order they were first seen.
  nodes: Map<string, GraphNode>
  edges: GraphEdge[]
  // unread are the listed Issues whose blockers failed or were not read;
  // the graph may miss their edges.
  unread: StatusIssue[]
}

// nodeKey is the case-insensitive key of OWNER/REPO#number.
export function nodeKey(repo: string, number: number): string {
  return `${repo}#${number}`.toLowerCase()
}

// nodeLabel names a node: #n in the graph's repository, OWNER/REPO#n
// otherwise.
export function nodeLabel(graph: Pick<Graph, 'repo'>, node: Pick<GraphNode, 'repo' | 'number'>): string {
  return node.repo.toLowerCase() === graph.repo.toLowerCase() ? `#${node.number}` : `${node.repo}#${node.number}`
}

export function buildGraph(view: Pick<RepoView, 'repo' | 'issues'>): Graph {
  const repo = ownerRepo(view.repo)
  const nodes = new Map<string, GraphNode>()
  const issues = view.issues ?? []
  for (const issue of issues) {
    const key = nodeKey(repo, issue.number)
    if (!nodes.has(key)) nodes.set(key, { kind: 'issue', key, repo, number: issue.number, issue })
  }
  const edges: GraphEdge[] = []
  const seen = new Set<string>()
  const unread: StatusIssue[] = []
  for (const issue of issues) {
    const from = nodeKey(repo, issue.number)
    if (issue.blockedByError || issue.blockedBy === undefined || issue.blockedBy === null) unread.push(issue)
    for (const b of issue.blockedBy ?? []) {
      const to = nodeKey(b.repo, b.number)
      if (!nodes.has(to)) nodes.set(to, { kind: 'blocker', key: to, repo: b.repo, number: b.number, blocker: b })
      const id = `${from}>${to}`
      if (seen.has(id)) continue
      seen.add(id)
      edges.push({ from, to, closed: b.state.toUpperCase() === 'CLOSED' })
    }
  }
  return { repo, nodes, edges, unread }
}

export interface GraphFilter {
  query: string
  // stages empty means every stage.
  stages: Stage[]
  paused: boolean
  pending: boolean
  // blocked keeps Issues with an open blocker.
  blocked: boolean
}

export const emptyFilter: GraphFilter = { query: '', stages: [], paused: false, pending: false, blocked: false }

export function isEmptyFilter(f: GraphFilter): boolean {
  return f.query.trim() === '' && f.stages.length === 0 && !f.paused && !f.pending && !f.blocked
}

// matches tests one listed Issue against the filter; every part must hold.
export function matches(issue: StatusIssue, f: GraphFilter): boolean {
  const q = f.query.trim().toLowerCase()
  if (q !== '') {
    const n = /^#?(\d+)$/.exec(q)
    const byNumber = n !== null && Number(n[1]) === issue.number
    if (!byNumber && !issue.title.toLowerCase().includes(q)) return false
  }
  if (f.stages.length > 0 && !f.stages.includes(stageOf(issue.labels))) return false
  if (f.paused && !issue.pause) return false
  if (f.pending && !issue.pending) return false
  if (f.blocked && blockersView(issue).open.length === 0) return false
  return true
}

export interface FilteredGraph {
  // matched are the keys of the listed Issues that pass, in node order.
  matched: string[]
  // context are the keys of the nodes a matched one depends on, directly or
  // through a chain, that are not matched themselves.
  context: string[]
  // edges are the edges among matched and context nodes.
  edges: GraphEdge[]
}

export function filterGraph(graph: Graph, f: GraphFilter): FilteredGraph {
  const matched: string[] = []
  for (const n of graph.nodes.values()) if (n.kind === 'issue' && matches(n.issue, f)) matched.push(n.key)
  const out = new Map<string, string[]>()
  for (const e of graph.edges) out.set(e.from, [...(out.get(e.from) ?? []), e.to])
  const visible = new Set(matched)
  const queue = [...matched]
  while (queue.length > 0) {
    for (const to of out.get(queue.shift()!) ?? []) {
      if (visible.has(to)) continue
      visible.add(to)
      queue.push(to)
    }
  }
  const isMatched = new Set(matched)
  const context = [...graph.nodes.keys()].filter((k) => visible.has(k) && !isMatched.has(k))
  const edges = graph.edges.filter((e) => visible.has(e.from) && visible.has(e.to))
  return { matched, context, edges }
}

export interface LayoutEdge extends GraphEdge {
  // cycle marks an edge that closes a cycle; it is drawn but not ranked.
  cycle: boolean
}

export interface Layout {
  // columns[r] holds the keys of rank r, top to bottom. Rank 0 has no shown
  // blocker; a higher rank stands right of every blocker it has.
  columns: string[][]
  // unlinked are the nodes with no shown edge, in the given order.
  unlinked: string[]
  edges: LayoutEdge[]
  // cycles are the keys of each found cycle, in edge order.
  cycles: string[][]
}

// compareKeys orders OWNER/REPO#n keys by repository, then by number.
export function compareKeys(a: string, b: string): number {
  const i = a.lastIndexOf('#')
  const j = b.lastIndexOf('#')
  const ra = a.slice(0, i)
  const rb = b.slice(0, j)
  if (ra !== rb) return ra < rb ? -1 : 1
  return Number(a.slice(i + 1)) - Number(b.slice(j + 1))
}

// layoutGraph ranks nodes by the longest path to a blocker without one.
// An edge that closes a cycle is found by a depth-first search and left out
// of the ranking, so the layout always ends.
export function layoutGraph(nodes: readonly string[], edges: readonly GraphEdge[]): Layout {
  const linked = new Set<string>()
  for (const e of edges) {
    linked.add(e.from)
    linked.add(e.to)
  }
  const unlinked = nodes.filter((k) => !linked.has(k))
  const order = nodes.filter((k) => linked.has(k)).sort(compareKeys)
  const out = new Map<string, number[]>()
  edges.forEach((e, i) => out.set(e.from, [...(out.get(e.from) ?? []), i]))

  // Iterative DFS: state 1 is on the stack, 2 is finished.
  const state = new Map<string, number>()
  const cycleEdge = new Set<number>()
  const cycles: string[][] = []
  for (const root of order) {
    if (state.has(root)) continue
    const stack: { key: string; next: number }[] = [{ key: root, next: 0 }]
    state.set(root, 1)
    while (stack.length > 0) {
      const top = stack[stack.length - 1]
      const list = out.get(top.key) ?? []
      if (top.next >= list.length) {
        state.set(top.key, 2)
        stack.pop()
        continue
      }
      const ei = list[top.next++]
      const to = edges[ei].to
      const s = state.get(to)
      if (s === 1) {
        cycleEdge.add(ei)
        const at = stack.findIndex((f) => f.key === to)
        cycles.push(stack.slice(at).map((f) => f.key))
      } else if (s === undefined) {
        state.set(to, 1)
        stack.push({ key: to, next: 0 })
      }
    }
  }

  // Ranks on the acyclic rest, in reverse finishing order of a DFS.
  const rank = new Map<string, number>()
  const rankOf = (start: string) => {
    const stack: { key: string; next: number; best: number }[] = [{ key: start, next: 0, best: 0 }]
    while (stack.length > 0) {
      const top = stack[stack.length - 1]
      const list = (out.get(top.key) ?? []).filter((i) => !cycleEdge.has(i))
      if (top.next >= list.length) {
        rank.set(top.key, top.best)
        stack.pop()
        if (stack.length > 0) {
          const parent = stack[stack.length - 1]
          parent.best = Math.max(parent.best, top.best + 1)
        }
        continue
      }
      const to = edges[list[top.next++]].to
      const r = rank.get(to)
      if (r !== undefined) top.best = Math.max(top.best, r + 1)
      else stack.push({ key: to, next: 0, best: 0 })
    }
  }
  for (const k of order) if (!rank.has(k)) rankOf(k)

  const columns: string[][] = []
  for (const k of order) {
    const r = rank.get(k)!
    ;(columns[r] ??= []).push(k)
  }
  // One pass by the mean row of each node's blockers, then by key.
  const row = new Map<string, number>()
  columns.forEach((col, r) => {
    if (r > 0) {
      const mean = new Map<string, number>()
      for (const k of col) {
        const rows = (out.get(k) ?? []).filter((i) => !cycleEdge.has(i)).map((i) => row.get(edges[i].to) ?? 0)
        mean.set(k, rows.length > 0 ? rows.reduce((a, b) => a + b, 0) / rows.length : 0)
      }
      col.sort((a, b) => mean.get(a)! - mean.get(b)! || compareKeys(a, b))
    }
    col.forEach((k, i) => row.set(k, i))
  })
  return {
    columns: columns.map((c) => c ?? []),
    unlinked,
    edges: edges.map((e, i) => ({ ...e, cycle: cycleEdge.has(i) })),
    cycles,
  }
}

// closedGroups lists, per dependent key, its closed blockers among the given
// edges, in key order (#409). A closed blocker shared by several dependents
// is in each of their groups. The graph draws each group as one marker on
// its dependent instead of a node per blocker.
export function closedGroups(graph: Pick<Graph, 'nodes'>, edges: readonly GraphEdge[]): Map<string, GraphNode[]> {
  const keys = new Map<string, string[]>()
  for (const e of edges) {
    if (!e.closed || !graph.nodes.has(e.to)) continue
    const list = keys.get(e.from) ?? []
    if (!list.includes(e.to)) list.push(e.to)
    keys.set(e.from, list)
  }
  const out = new Map<string, GraphNode[]>()
  for (const [from, list] of keys) out.set(from, list.sort(compareKeys).map((k) => graph.nodes.get(k)!))
  return out
}

// groupLabel is the short label of a closed group, such as
// "5 closed · #353 #354 #355 …": the count, then the first max labels.
export function groupLabel(graph: Pick<Graph, 'repo'>, group: readonly Pick<GraphNode, 'repo' | 'number'>[], max = 3): string {
  const names = group.slice(0, max).map((n) => nodeLabel(graph, n))
  if (group.length > max) names.push('…')
  return `${group.length} closed · ${names.join(' ')}`
}

// Direction is the flow of the drawn graph: LR puts blockers left of their
// dependents, TB puts them above, one node per row, for narrow regions.
export type Direction = 'LR' | 'TB'

export interface Size {
  width: number
  height: number
}

export interface Box extends Size {
  // x and y are the top left corner.
  x: number
  y: number
}

// Port is where one edge meets a node's side: the index-th of count points
// spread evenly along that side.
export interface Port {
  index: number
  count: number
}

export interface Point {
  x: number
  y: number
}

// Side is the side of a node where a port sits.
export type Side = 'left' | 'right' | 'top' | 'bottom'

// PlacedEdge is stored from the dependent (from) to its blocker (to) but
// drawn from the blocker to the dependent, where the arrow head is.
export interface PlacedEdge extends LayoutEdge {
  // id is "from>to".
  id: string
  // In LR fromPort sits on the dependent's left side and toPort on the
  // blocker's right side. In TB fromPort sits on the dependent's top side and
  // toPort on the blocker's bottom side.
  fromPort: Port
  toPort: Port
  // lane is the edge's vertical lane in the TB gutter, 0 nearest the
  // nodes, of lanes in all. A dependent's edges that skip rows and close no
  // cycle share one lane (its trunk) and a cycle edge has its own; those
  // whose spans overlap never share one. An edge between neighbouring rows
  // uses no lane (null). LR edges have lane 0 of 1.
  lane: number | null
  lanes: number
  // route is the TB path as corner points from the blocker's port to the
  // dependent's port, all runs horizontal or vertical. It is empty in LR.
  route: Point[]
}

export interface Placement {
  direction: Direction
  boxes: Map<string, Box>
  // order lists the keys in reading order: by rank, then by row.
  order: string[]
  edges: PlacedEdge[]
  width: number
  height: number
}

// graphSpacing is the gap between ranks and between nodes of one rank, and
// in TB the gutter left of the nodes that the edges bow into.
export const graphSpacing = { rank: 96, node: 24, row: 20, gutter: 56 } as const

// runSpacing is the height a TB gap grows by for each horizontal run in it
// beyond the first.
export const runSpacing = 6

// positionGraph places the full nodes of the graph. keys are the nodes to
// place, edges the edges among them (open edges: closed blockers are drawn
// as markers instead). LR runs dagre on blocker → dependent so blockers
// stand left, and each edge gets its own port on both nodes, ordered by the
// position of its other end. TB stacks one node per row in layoutGraph's
// rank and row order, blockers above, and routes every edge from its
// blocker's bottom to its dependent's top (see placeTB).
export function positionGraph(keys: readonly string[], edges: readonly GraphEdge[], sizes: ReadonlyMap<string, Size>, direction: Direction): Placement {
  const layout = layoutGraph(keys, edges)
  const order = [...layout.columns.flat(), ...layout.unlinked]
  const size = (k: string): Size => sizes.get(k) ?? { width: 0, height: 0 }
  if (direction === 'TB') return { direction, order, ...placeTB(order, layout.edges, size) }

  const boxes = new Map<string, Box>()
  const g = new dagre.graphlib.Graph()
  g.setGraph({ rankdir: 'LR', ranksep: graphSpacing.rank, nodesep: graphSpacing.node, marginx: 0, marginy: 0 })
  g.setDefaultEdgeLabel(() => ({}))
  for (const k of order) g.setNode(k, { ...size(k) })
  for (const e of layout.edges) if (!e.cycle) g.setEdge(e.to, e.from)
  dagre.layout(g)
  for (const k of order) {
    const n = g.node(k)
    boxes.set(k, { x: n.x - n.width / 2, y: n.y - n.height / 2, ...size(k) })
  }
  let minX = Infinity
  let minY = Infinity
  for (const b of boxes.values()) {
    minX = Math.min(minX, b.x)
    minY = Math.min(minY, b.y)
  }
  let width = 0
  let height = 0
  for (const b of boxes.values()) {
    b.x -= minX
    b.y -= minY
    width = Math.max(width, b.x + b.width)
    height = Math.max(height, b.y + b.height)
  }

  // Ends on each side of each node, sorted by the centre of the node at
  // their other end.
  const centre = (k: string) => {
    const b = boxes.get(k)!
    return { x: b.x + b.width / 2, y: b.y + b.height / 2 }
  }
  const ends = new Map<string, { edge: number; at: 'from' | 'to'; x: number; y: number }[]>()
  layout.edges.forEach((e, i) => {
    const add = (k: string, at: 'from' | 'to', other: string) => {
      const s = `${k}|${at === 'from' ? 'left' : 'right'}`
      ends.set(s, [...(ends.get(s) ?? []), { edge: i, at, ...centre(other) }])
    }
    add(e.from, 'from', e.to)
    add(e.to, 'to', e.from)
  })
  const ports = layout.edges.map(() => ({ from: { index: 0, count: 1 }, to: { index: 0, count: 1 } }))
  for (const list of ends.values()) {
    list.sort((a, b) => a.y - b.y || a.x - b.x || a.edge - b.edge)
    list.forEach((end, index) => {
      ports[end.edge][end.at] = { index, count: list.length }
    })
  }
  return {
    direction,
    boxes,
    order,
    edges: layout.edges.map((e, i) => ({ ...e, id: `${e.from}>${e.to}`, fromPort: ports[i].from, toPort: ports[i].to, lane: 0, lanes: 1, route: [] })),
    width: order.length > 0 ? width : 0,
    height: order.length > 0 ? height : 0,
  }
}

// placeTB stacks the nodes in one column right of the gutter and routes each
// edge from its blocker's bottom to its dependent's top, so no edge lies
// under a node. Gap g lies above row g: gap 0 above the first row, gap n
// below the last. Horizontal runs lie only in gaps; a gap grows by
// runSpacing for each run beyond the first (and exists above the first row
// or below the last only when a cycle edge needs a run there).
//
// An edge between neighbouring rows runs straight down the gap, with one
// jog when its two ports differ in x. An edge that skips rows leaves its
// blocker's bottom, runs in the gap below it to its lane in the gutter,
// follows the lane to the gap above its dependent, and runs back to the
// dependent's top port; a dependent's skipping edges share one lane (its
// trunk). A cycle edge has its own lane and goes up it to the dependent's
// top. Lanes go by span in gaps, shortest nearest the nodes; spans that
// share a gap never share a lane.
//
// Ports on a bottom or top side go left to right by lane, outermost lane
// first, and the neighbouring-row edge takes the rightmost. In a gap, from
// top to bottom: the runs leaving the row above (leftmost port first), the
// jog, then the runs into the row below (rightmost port first), so runs and
// the stubs between runs and ports do not cross.
function placeTB(order: readonly string[], edges: readonly LayoutEdge[], size: (k: string) => Size): Pick<Placement, 'boxes' | 'edges' | 'width' | 'height'> {
  const n = order.length
  const boxes = new Map<string, Box>()
  if (n === 0) return { boxes, edges: [], width: 0, height: 0 }
  const rowOf = new Map(order.map((k, i) => [k, i]))
  const info = edges.map((e) => {
    const rb = rowOf.get(e.to)!
    const rd = rowOf.get(e.from)!
    return { rb, rd, kind: e.cycle || rb >= rd ? ('cycle' as const) : rb === rd - 1 ? ('adjacent' as const) : ('skip' as const) }
  })

  // Lanes: a dependent's skipping edges are one group; a cycle edge is its own.
  const trunk = new Map<string, number[]>()
  const groups: { edges: number[]; lo: number; hi: number }[] = []
  edges.forEach((e, i) => {
    if (info[i].kind === 'skip') trunk.set(e.from, [...(trunk.get(e.from) ?? []), i])
    else if (info[i].kind === 'cycle') {
      const a = info[i].rd
      const b = info[i].rb + 1
      groups.push({ edges: [i], lo: Math.min(a, b), hi: Math.max(a, b) })
    }
  })
  for (const list of trunk.values()) groups.push({ edges: list, lo: Math.min(...list.map((i) => info[i].rb)) + 1, hi: info[list[0]].rd })
  groups.sort((a, b) => a.hi - a.lo - (b.hi - b.lo) || a.lo - b.lo || a.edges[0] - b.edges[0])
  const lane: (number | null)[] = edges.map(() => null)
  const taken: { lo: number; hi: number }[][] = []
  for (const gr of groups) {
    let l = 0
    while (taken[l]?.some((t) => t.lo <= gr.hi && gr.lo <= t.hi)) l++
    ;(taken[l] ??= []).push(gr)
    for (const i of gr.edges) lane[i] = l
  }
  const lanes = Math.max(1, taken.length)

  // Ports: lane edges by lane, outermost first, the neighbouring-row edge last.
  const ports = edges.map(() => ({ from: { index: 0, count: 1 }, to: { index: 0, count: 1 } }))
  const bySide = (at: 'from' | 'to') => {
    const lists = new Map<string, number[]>()
    edges.forEach((e, i) => lists.set(e[at], [...(lists.get(e[at]) ?? []), i]))
    for (const list of lists.values()) {
      list.sort((a, b) => {
        const adj = Number(info[a].kind === 'adjacent') - Number(info[b].kind === 'adjacent')
        if (adj !== 0) return adj
        const other = at === 'from' ? 'rb' : 'rd'
        return (lane[b] ?? 0) - (lane[a] ?? 0) || info[a][other] - info[b][other] || a - b
      })
      list.forEach((i, index) => {
        ports[i][at] = { index, count: list.length }
      })
    }
  }
  bySide('from')
  bySide('to')

  // Runs per gap, top to bottom: leaving, jog, entering.
  const x = graphSpacing.gutter
  const widthOf = (k: string) => size(k).width
  const portX = (k: string, port: Port) => portPoint({ x, y: 0, width: widthOf(k), height: 0 }, port, 'top').x
  const leaving: number[][] = Array.from({ length: n + 1 }, () => [])
  const entering: number[][] = Array.from({ length: n + 1 }, () => [])
  const jogs: number[][] = Array.from({ length: n + 1 }, () => [])
  edges.forEach((e, i) => {
    if (info[i].kind === 'adjacent') {
      if (portX(e.to, ports[i].to) !== portX(e.from, ports[i].from)) jogs[info[i].rd].push(i)
    } else {
      leaving[info[i].rb + 1].push(i)
      entering[info[i].rd].push(i)
    }
  })
  const gapSize = (g: number) => {
    const runs = leaving[g].length + jogs[g].length + entering[g].length
    return runs === 0 ? (g === 0 || g === n ? 0 : graphSpacing.row) : graphSpacing.row + runSpacing * (runs - 1)
  }
  const gapTop: number[] = []
  let y = gapSize(0)
  gapTop[0] = 0
  order.forEach((k, i) => {
    const s = size(k)
    boxes.set(k, { x, y, ...s })
    y += s.height
    gapTop[i + 1] = y
    y += gapSize(i + 1)
  })
  const height = y
  const leaveY = new Map<number, number>()
  const jogY = new Map<number, number>()
  const enterY = new Map<number, number>()
  for (let g = 0; g <= n; g++) {
    const left = [...leaving[g]].sort((a, b) => ports[a].to.index - ports[b].to.index || a - b)
    const right = [...entering[g]].sort((a, b) => ports[b].from.index - ports[a].from.index || a - b)
    const seq = [...left, ...jogs[g], ...right]
    const mid = gapTop[g] + gapSize(g) / 2
    seq.forEach((i, j) => {
      const at = mid + runSpacing * (j - (seq.length - 1) / 2)
      if (j < left.length) leaveY.set(i, at)
      else if (j < left.length + jogs[g].length) jogY.set(i, at)
      else enterY.set(i, at)
    })
  }

  const placed = edges.map((e, i): PlacedEdge => {
    const p = portPoint(boxes.get(e.to)!, ports[i].to, 'bottom')
    const q = portPoint(boxes.get(e.from)!, ports[i].from, 'top')
    const pts: Point[] =
      info[i].kind === 'adjacent'
        ? jogY.has(i)
          ? [p, { x: p.x, y: jogY.get(i)! }, { x: q.x, y: jogY.get(i)! }, q]
          : [p, q]
        : [p, { x: p.x, y: leaveY.get(i)! }, { x: laneX(lane[i]!, lanes), y: leaveY.get(i)! }, { x: laneX(lane[i]!, lanes), y: enterY.get(i)! }, { x: q.x, y: enterY.get(i)! }, q]
    return { ...e, id: `${e.from}>${e.to}`, fromPort: ports[i].from, toPort: ports[i].to, lane: lane[i], lanes, route: simplifyRoute(pts) }
  })
  let width = 0
  for (const b of boxes.values()) width = Math.max(width, b.x + b.width)
  return { boxes, edges: placed, width, height }
}

// simplifyRoute drops repeated points and points in the middle of a
// straight run.
function simplifyRoute(pts: readonly Point[]): Point[] {
  const out: Point[] = []
  for (const p of pts) {
    const last = out[out.length - 1]
    if (last && last.x === p.x && last.y === p.y) continue
    const prev = out[out.length - 2]
    if (prev && last && ((prev.x === last.x && last.x === p.x) || (prev.y === last.y && last.y === p.y))) out.pop()
    out.push(p)
  }
  return out
}

// portPoint is where a port meets its node: on the left or right side,
// spread evenly from top to bottom, or on the top or bottom side, spread
// evenly from left to right and kept off the rounded corners.
export function portPoint(box: Box, port: Port, side: Side): Point {
  const t = (port.index + 1) / (port.count + 1)
  if (side === 'left' || side === 'right') return { x: side === 'right' ? box.x + box.width : box.x, y: box.y + box.height * t }
  const inset = Math.min(10, box.width / 4)
  return { x: box.x + inset + (box.width - 2 * inset) * t, y: side === 'bottom' ? box.y + box.height : box.y }
}

// laneX is the x of a TB lane: lanes spread across the gutter, lane 0
// nearest the nodes.
export function laneX(lane: number, lanes: number): number {
  const width = graphSpacing.gutter - 10
  return graphSpacing.gutter - 6 - (width * (lane + 0.5)) / lanes
}

// edgePath is the SVG path of one placed edge, drawn from the blocker to the
// dependent, where the arrow head goes. In LR it leaves the blocker's right
// side and reaches the dependent's left side. In TB it follows the edge's
// route from the blocker's bottom to the dependent's top, with rounded
// corners.
export function edgePath(placement: Pick<Placement, 'direction' | 'boxes'>, edge: PlacedEdge): string {
  const r = (n: number) => Math.round(n * 10) / 10
  if (placement.direction === 'TB') {
    const pts = edge.route
    if (pts.length < 2) return ''
    let d = `M ${r(pts[0].x)} ${r(pts[0].y)}`
    for (let i = 1; i < pts.length - 1; i++) {
      const a = pts[i - 1]
      const p = pts[i]
      const b = pts[i + 1]
      const c = Math.min(6, (Math.abs(p.x - a.x) + Math.abs(p.y - a.y)) / 2, (Math.abs(b.x - p.x) + Math.abs(b.y - p.y)) / 2)
      const s = { x: p.x - Math.sign(p.x - a.x) * c, y: p.y - Math.sign(p.y - a.y) * c }
      const e = { x: p.x + Math.sign(b.x - p.x) * c, y: p.y + Math.sign(b.y - p.y) * c }
      d += ` L ${r(s.x)} ${r(s.y)} Q ${r(p.x)} ${r(p.y)} ${r(e.x)} ${r(e.y)}`
    }
    const end = pts[pts.length - 1]
    return `${d} L ${r(end.x)} ${r(end.y)}`
  }
  const a = placement.boxes.get(edge.from)
  const b = placement.boxes.get(edge.to)
  if (!a || !b) return ''
  const p = portPoint(a, edge.fromPort, 'left')
  const q = portPoint(b, edge.toPort, 'right')
  const dx = Math.max(24, Math.abs(p.x - q.x) / 2)
  return `M ${r(q.x)} ${r(q.y)} C ${r(q.x + dx)} ${r(q.y)}, ${r(p.x - dx)} ${r(p.y)}, ${r(p.x)} ${r(p.y)}`
}

// nodeName is the accessible name of a node on the canvas: its label and
// title, then its stage (from labels) or blocker state, whether it stands
// as context and how many closed blockers its marker holds.
export function nodeName(graph: Pick<Graph, 'repo'>, node: GraphNode, context: boolean, closed: number): string {
  const parts = [
    node.kind === 'issue'
      ? `${nodeLabel(graph, node)} ${node.issue.title}, stage ${stageLabels[stageOf(node.issue.labels)]}`
      : `${nodeLabel(graph, node)} ${node.blocker.title}, ${node.blocker.state.toUpperCase() === 'CLOSED' ? 'closed' : 'open'} blocker not listed here`,
  ]
  if (context) parts.push('context: blocks a shown Issue')
  if (closed > 0) parts.push(`${closed} closed ${closed === 1 ? 'blocker' : 'blockers'}`)
  return parts.join(', ')
}

// edgeName is the accessible name of a Blocked by edge: the dependent's
// label, then the blocker's (OWNER/REPO#n when it is in another repository).
export function edgeName(graph: Pick<Graph, 'repo'>, from: GraphNode, to: GraphNode): string {
  return `${nodeLabel(graph, from)} blocked by ${nodeLabel(graph, to)}`
}

// UnlinkedGroupId names a group of the Issues without dependencies: a
// stage from labels, or held for a paused or pending Issue.
export type UnlinkedGroupId = 'scope' | 'shape' | 'deliver' | 'done' | 'none' | 'held'

export interface UnlinkedGroup {
  id: UnlinkedGroupId
  label: string
  keys: string[]
}

// The groups follow the stage track's order, then Not in Nibfin, then
// Paused or Pending.
const unlinkedOrder: readonly UnlinkedGroupId[] = ['scope', 'shape', 'deliver', 'done', 'none', 'held']

export const heldLabel = 'Paused or Pending'

export interface HeldFlag {
  key: 'paused' | 'pending'
  label: string
  tone: 'info' | 'warning'
}

// heldFlags are the flags of a held row: Paused, and the repair state of a
// pending Issue (Proposal R9.52), or Pending when it was not read.
export function heldFlags(issue: StatusIssue): HeldFlag[] {
  const out: HeldFlag[] = []
  if (issue.pause) out.push({ key: 'paused', label: 'Paused', tone: 'warning' })
  if (issue.pending) {
    const look = issue.repair ? repairLook(issue.repair) : { label: 'Pending', tone: 'warning' as const }
    out.push({ key: 'pending', label: look.label, tone: look.tone })
  }
  return out
}

// unlinkedGroups groups the Issues without dependencies (#496): a paused or
// pending Issue only under Paused or Pending, any other under its stage from
// labels. Groups keep the given order of keys and empty ones are dropped.
export function unlinkedGroups(graph: Pick<Graph, 'nodes'>, keys: readonly string[]): UnlinkedGroup[] {
  const by = new Map<UnlinkedGroupId, string[]>()
  for (const k of keys) {
    const node = graph.nodes.get(k)
    if (!node) continue
    const id: UnlinkedGroupId = node.kind !== 'issue' ? 'none' : node.issue.pause || node.issue.pending ? 'held' : stageOf(node.issue.labels)
    by.set(id, [...(by.get(id) ?? []), k])
  }
  return unlinkedOrder
    .filter((id) => by.has(id))
    .map((id) => ({ id, label: id === 'held' ? heldLabel : stageLabels[id], keys: by.get(id)! }))
}
