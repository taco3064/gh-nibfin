// What the delivered-trend card shows, mapped from the result of
// view_delivered (Proposal R14.28, R14.29). The result is external input: a
// field of the wrong type counts as not read, is named in a note or shown as
// a dash, and is never shown as zero (Proposal R9.34). No count is estimated.

import { trendDay, zoneToday } from '@/app/lib/summary'
import { englishText, type CardText } from '@/lib/card-text'

import { list, rec, text, type Rec } from './cards'

export interface RepoCount {
  repo: string
  count: number
}

export interface DeliveredDay {
  date: string
  total: number | null
  // repos are the day's counts per repository, every one by name, in the
  // legend's order.
  repos: RepoCount[]
  // segments are the day's counts per color.
  segments: { key: string; count: number }[]
  incomplete: boolean
}

export interface LegendEntry {
  // color is the series color's number, 1 to seriesColors.
  color: number
  label: string
  total: number
}

export interface DeliveredData {
  // first and last are the period's first and last date.
  first?: string
  last?: string
  timeZone?: string
  scope: string
  total: number | null
  legend: LegendEntry[]
  // days is null when they were not read.
  days: DeliveredDay[] | null
  // today is set only when the period ends today in its time zone.
  today?: string
}

export const seriesColors = 6

const count = (v: unknown): number | null => (typeof v === 'number' && Number.isInteger(v) && v >= 0 ? v : null)

const byName = (a: string, b: string) => a.localeCompare(b, 'en', { sensitivity: 'base' })

function repoCounts(value: unknown, field: 'count' | 'total'): RepoCount[] {
  return list(value).flatMap((v) => {
    const repo = text(rec(v).repo)
    const n = count(rec(v)[field])
    return repo !== undefined && n !== null ? [{ repo, count: n }] : []
  })
}

// colorsOf gives the repositories colors in legend order. With more of them
// than colors, the smallest share the last one.
function colorsOf(repos: RepoCount[], words: CardText): { legend: LegendEntry[]; color: Map<string, number> } {
  const own = repos.length > seriesColors ? seriesColors - 1 : repos.length
  const legend = repos.slice(0, own).map((r, i) => ({ color: i + 1, label: r.repo, total: r.count }))
  const rest = repos.slice(own)
  if (rest.length > 0) {
    legend.push({ color: seriesColors, label: words.t('delivered.others', { count: rest.length }), total: rest.reduce((n, r) => n + r.count, 0) })
  }
  return { legend, color: new Map(repos.map((r, i) => [r.repo, Math.min(i + 1, seriesColors)])) }
}

function scopeLabel(scope: Rec, words: CardText): string {
  const repo = text(scope.repo)
  const project = text(scope.project)
  const org = text(scope.org)
  if (repo) return repo
  if (project) return words.t('delivered.project', { project })
  return org || words.t('delivered.all')
}

const isDate = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(v)

// deliveredCard maps the result of view_delivered, called with args, and the
// notes that name what was not read.
export function deliveredCard(result: Rec, args: Rec, now = new Date(), words: CardText = englishText): { delivered: DeliveredData; notes: string[]; complete: boolean } {
  const notes: string[] = []
  const totals = repoCounts(result.repos, 'total').sort((a, b) => b.count - a.count || byName(a.repo, b.repo))
  const { legend, color } = colorsOf(totals, words)
  const order = new Map(totals.map((r, i) => [r.repo, i]))
  const rank = (repo: string) => order.get(repo) ?? totals.length

  const reasons = new Set<string>()
  const raw = Array.isArray(result.days) ? list(result.days).map(rec) : undefined
  const days = raw
    ?.filter((d) => isDate(d.date))
    .map((d): DeliveredDay => {
      for (const why of list(d.incomplete).map(rec)) {
        const reason = [text(why.code), text(why.message)].filter(Boolean).join(': ')
        if (reason) reasons.add(reason)
      }
      const repos = repoCounts(d.repos, 'count').sort((a, b) => rank(a.repo) - rank(b.repo) || byName(a.repo, b.repo))
      const colored = new Map<number, number>()
      for (const r of repos) {
        const c = color.get(r.repo) ?? seriesColors
        colored.set(c, (colored.get(c) ?? 0) + r.count)
      }
      return {
        date: d.date as string,
        total: count(d.total),
        repos,
        segments: [...colored].sort((a, b) => a[0] - b[0]).map(([c, n]) => ({ key: String(c), count: n })),
        incomplete: d.complete !== true,
      }
    })

  const total = count(result.total)
  const complete = result.complete === true && days !== undefined && days.every((d) => !d.incomplete)
  if (!days) notes.push(words.t('delivered.noteCounts'))
  else if (days.length < raw!.length) notes.push(words.t('delivered.noteDays'))
  if (days && total === null) notes.push(words.t('delivered.noteTotal'))
  if (days && !Array.isArray(result.repos)) notes.push(words.t('delivered.noteRepos'))
  notes.push(...reasons)
  if (days && !complete && notes.length === 0) notes.push(words.t('delivered.noteEveryDay'))

  const timeZone = text(result.time_zone)
  const first = days?.[0]?.date
  const last = days?.at(-1)?.date
  const today = timeZone && last && zoneToday(timeZone, now) === last ? last : undefined
  return {
    delivered: {
      ...(first ? { first } : {}),
      ...(last ? { last } : {}),
      ...(timeZone ? { timeZone } : {}),
      scope: scopeLabel(result.scope === undefined ? args : rec(result.scope), words),
      total,
      legend,
      days: days ?? null,
      ...(today ? { today } : {}),
    },
    notes,
    complete,
  }
}

// periodLabel is the period as "Thu 4 Dec – Wed 10 Dec", one date for one
// day, or nothing when the days were not read.
export function periodLabel({ first, last }: Pick<DeliveredData, 'first' | 'last'>): string {
  if (!first || !last) return ''
  return first === last ? trendDay(first).long : `${trendDay(first).long} – ${trendDay(last).long}`
}

// repoWords lists a day's repositories as "a/b 3, a/c 2".
export function repoWords(day: DeliveredDay): string {
  return day.repos
    .filter((r) => r.count > 0)
    .map((r) => `${r.repo} ${r.count}`)
    .join(', ')
}

// daySentence reads one day aloud.
export function daySentence(day: DeliveredDay, today: boolean, words: CardText = englishText): string {
  const repos = repoWords(day)
  const counted = day.total === null ? words.t('delivered.dayUnread') : words.t('delivered.dayCount', { count: day.total })
  const date = `${trendDay(day.date).long}${today ? ` (${words.t('delivered.today')})` : ''}`
  return words.t('delivered.day', {
    date,
    summary: `${counted}${repos ? ` (${repos})` : ''}${day.incomplete ? `, ${words.t('delivered.dayIncomplete')}` : ''}`,
  })
}
