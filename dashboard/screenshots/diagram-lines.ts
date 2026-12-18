import type { Locator } from '@playwright/test'

// Shared check of the lines and labels of a diagram figure's shown drawing: no
// two lines cross, no line runs through another line's label, and no two
// labels overlap. diagram-fit checks which presentation shows and that text
// stays in its box, not this. Lines that only meet, such as two ending at one
// box, do not cross.

export interface Lines {
  // edges is how many drawn lines were checked; a stacked layout has none.
  edges: number
  problems: string[]
}

export async function measureDiagramLines(figure: Locator): Promise<Lines> {
  return figure.evaluate((fig) => {
    type Point = { x: number; y: number }
    const eps = 0.5
    const problems: string[] = []
    let count = 0
    // corners reads a drawn path back into its polyline: a rounded corner
    // "L p Q b q" is the corner b.
    const corners = (d: string): Point[] => {
      const points: Point[] = []
      for (const [, command, x, y] of d.matchAll(/([MLQ])(-?[\d.]+),(-?[\d.]+)(?: -?[\d.]+,-?[\d.]+)?/g)) {
        if (command === 'Q') points.pop()
        points.push({ x: Number(x), y: Number(y) })
      }
      return points
    }
    const segments = (points: Point[]) => points.slice(1).map((b, i) => [points[i], b] as const)
    // side is which side of the line through a and b the point p is on.
    const side = (a: Point, b: Point, p: Point) => {
      const d = ((b.x - a.x) * (p.y - a.y) - (b.y - a.y) * (p.x - a.x)) / (Math.hypot(b.x - a.x, b.y - a.y) || 1)
      return Math.abs(d) <= eps ? 0 : Math.sign(d)
    }
    const cross = (a: Point, b: Point, c: Point, d: Point) => side(a, b, c) * side(a, b, d) < 0 && side(c, d, a) * side(c, d, b) < 0
    // through reports whether the segment a–b has a part inside the box, by
    // clipping it to the box's two ranges.
    const through = (a: Point, b: Point, box: DOMRect) => {
      let from = 0
      let to = 1
      for (const [start, delta, low, high] of [
        [a.x, b.x - a.x, box.x + eps, box.x + box.width - eps],
        [a.y, b.y - a.y, box.y + eps, box.y + box.height - eps],
      ]) {
        if (delta === 0) {
          if (start <= low || start >= high) return false
          continue
        }
        const [t1, t2] = [(low - start) / delta, (high - start) / delta]
        from = Math.max(from, Math.min(t1, t2))
        to = Math.min(to, Math.max(t1, t2))
      }
      return from < to
    }
    for (const svg of fig.querySelectorAll<SVGSVGElement>('svg[data-direction]')) {
      if (svg.getClientRects().length === 0 || svg.getBoundingClientRect().width === 0) continue
      const edges = [...svg.querySelectorAll<SVGPathElement>('path[data-edge]')].map((p) => ({
        id: p.dataset.edge!,
        lines: segments(corners(p.getAttribute('d')!)),
      }))
      const labels = [...svg.querySelectorAll<SVGGElement>('g[data-edge-label]')].map((g) => ({
        id: g.dataset.edgeLabel!,
        text: g.textContent,
        box: g.querySelector('rect')!.getBBox(),
      }))
      count += edges.length
      edges.forEach((e, i) => {
        for (const f of edges.slice(i + 1)) {
          if (e.lines.some(([a, b]) => f.lines.some(([c, d]) => cross(a, b, c, d)))) problems.push(`lines ${e.id} and ${f.id} cross`)
        }
        for (const l of labels) {
          if (l.id !== e.id && e.lines.some(([a, b]) => through(a, b, l.box))) problems.push(`line ${e.id} runs through the label "${l.text}"`)
        }
      })
      labels.forEach((l, i) => {
        for (const m of labels.slice(i + 1)) {
          const [a, b] = [l.box, m.box]
          if (a.x + eps < b.x + b.width && b.x + eps < a.x + a.width && a.y + eps < b.y + b.height && b.y + eps < a.y + a.height) {
            problems.push(`labels "${l.text}" and "${m.text}" overlap`)
          }
        }
      })
    }
    return { edges: count, problems }
  })
}
