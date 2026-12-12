import { readFileSync } from 'node:fs'

import { describe, expect, it } from 'vitest'

import { layoutDiagram, type Direction } from '@/app/components/diagram/layout'

import { architecture } from './architecture'

const page = readFileSync(new URL('../content/docs/how-it-works/security.mdx', import.meta.url), 'utf8')

const node = (id: string) => architecture.nodes.find((n) => n.id === id)
const edge = (from: string, to: string) => architecture.edges.find((e) => e.from === from && e.to === to)

type Box = { x: number; y: number; width: number; height: number }
const inside = (b: Box, x: number, y: number) => x > b.x + 2 && x < b.x + b.width - 2 && y > b.y + 2 && y < b.y + b.height - 2

// crossings lists the edges that run through a box other than their own
// ends, or through another edge's label.
function crossings(direction: Direction): string[] {
  const p = layoutDiagram(architecture, direction)
  const found = new Set<string>()
  for (const e of p.edges) {
    const others: [string, Box][] = [
      ...p.nodes.filter((n) => n.id !== e.from && n.id !== e.to).map((n): [string, Box] => [n.id, n]),
      ...p.edges.filter((o) => o !== e && o.label).map((o): [string, Box] => [`label ${o.from} -> ${o.to}`, o.label!]),
    ]
    for (let i = 0; i + 1 < e.points.length; i++) {
      const a = e.points[i]
      const b = e.points[i + 1]
      for (let t = 0.02; t < 1; t += 0.02) {
        const x = a.x + (b.x - a.x) * t
        const y = a.y + (b.y - a.y) * t
        for (const [name, box] of others) if (inside(box, x, y)) found.add(`${e.from} -> ${e.to} crosses ${name}`)
      }
    }
  }
  return [...found]
}

describe('architecture', () => {
  it('lays out in both directions without an edge crossing a box or label', () => {
    expect(crossings('LR')).toEqual([])
    expect(crossings('TB')).toEqual([])
  })

  it('has the four groups and puts each part in its group', () => {
    expect(architecture.groups?.map((g) => g.id)).toEqual(['person', 'github', 'cloudflare', 'host'])
    const groups: Record<string, string[]> = {
      person: ['cli', 'dashboard'],
      github: ['app', 'repo', 'image'],
      cloudflare: ['worker'],
      host: ['machine', 'nibfin-host', 'job', 'login'],
    }
    for (const [group, ids] of Object.entries(groups)) {
      for (const id of ids) expect(node(id)?.group, id).toBe(group)
    }
    expect(architecture.nodes).toHaveLength(10)
  })

  it('labels every edge', () => {
    for (const e of architecture.edges) expect(e.label, `${e.from} -> ${e.to}`).toBeTruthy()
  })

  it('draws the path from a repository event to the job container and back', () => {
    expect(edge('repo', 'app')?.label).toMatch(/events/)
    expect(edge('app', 'worker')?.label).toMatch(/signed webhooks/)
    expect(edge('worker', 'nibfin-host')?.label).toMatch(/Jobs/)
    expect(edge('nibfin-host', 'job')?.label).toMatch(/starts/)
    expect(edge('job', 'repo')?.label).toMatch(/pushes and pull requests/)
    expect(edge('image', 'job')?.label).toMatch(/pull by digest/)
    expect(edge('login', 'job')?.label).toMatch(/mounted/)
  })

  it('shows that the host only connects out', () => {
    expect(edge('nibfin-host', 'worker')?.label).toMatch(/connects out/)
    expect(node('nibfin-host')?.detail).toMatch(/no inbound port/)
    const intoHost = architecture.edges.filter((e) => e.to === 'nibfin-host').map((e) => e.from)
    expect(intoHost.sort()).toEqual(['cli', 'machine', 'worker'])
  })

  it('draws what the commands set up', () => {
    expect(edge('cli', 'app')?.label).toMatch(/^setup/)
    expect(edge('cli', 'worker')?.label).toMatch(/register/)
    expect(edge('cli', 'nibfin-host')?.label).toMatch(/^station add/)
    expect(edge('machine', 'nibfin-host')).toBeDefined()
    expect(node('dashboard')?.detail).toMatch(/gh nibfin dashboard/)
    expect(node('dashboard')?.detail).toMatch(/127\.0\.0\.1 only/)
  })

  it('keeps the App key and the webhook secret in the Worker only', () => {
    const credential = /private key|webhook secret/i
    const holders = architecture.nodes.filter((n) => [n.title, n.detail ?? '', ...(n.badges ?? [])].some((text) => credential.test(text)))
    expect(holders.map((n) => n.id)).toEqual(['worker'])
    expect(node('worker')?.badges).toEqual(['App private key', 'webhook secret'])
    expect(node('worker')?.detail).toMatch(/as secrets/)
    for (const e of architecture.edges) expect(e.label).not.toMatch(credential)
    expect(edge('worker', 'nibfin-host')?.label).toMatch(/short-lived tokens/)
  })

  it('puts no Nibfin file or Secret in the repository', () => {
    expect(node('repo')?.detail).toMatch(/no Nibfin files/)
    expect(JSON.stringify(node('repo'))).not.toMatch(/secret|workflow/i)
    expect(architecture.edges.filter((e) => e.from === 'cli' && e.to === 'repo')).toEqual([])
  })

  it('uses only badge terms the page states', () => {
    for (const n of architecture.nodes) {
      for (const badge of n.badges ?? []) expect(page, badge).toContain(badge)
    }
  })
})
