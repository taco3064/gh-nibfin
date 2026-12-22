// The translator of the in-chat cards (Proposal R14.35). The view reads the
// `labels` input of the tool that opened it, an object that maps keys of the
// string table (card-strings.ts) to translated texts, and shows a
// translation where there is a usable one and the English text everywhere
// else. Components read it through the context: without a provider, as in
// the Dashboard, they get the English texts.

import { createContext, Fragment, useContext, type ReactNode } from 'react'

import { staticStrings, type CardKey } from './card-strings'

export type { CardKey } from './card-strings'

// Values are the values from the data that replace the `{name}` places of a
// text.
export type Values = Record<string, string | number>

export interface CardText {
  // t is the text of key with its places filled.
  t: (key: CardKey, values?: Values) => string
  // node is the same text where a place is filled with an element, for a
  // value the card sets apart (such as a bold count).
  node: (key: CardKey, values: Record<string, ReactNode>) => ReactNode
  // command is a command's own text: its translation when the labels give
  // one, else the text the command definition carries.
  command: (command: { api?: string; short: string; long?: string }, part: 'short' | 'long') => string
}

const place = /\{(\w+)\}/g

const placesOf = (text: string): string[] => [...text.matchAll(place)].map((m) => m[1])

// usable is a translation: a non-empty string.
const usable = (v: unknown): v is string => typeof v === 'string' && v !== ''

// cardText builds the translator of one set of labels. labels is external
// input written by a model, so every shape is accepted: anything that is not
// an object, or a key it does not hold, gives the English text. A
// translation that leaves out a `{name}` place of its English text gives the
// English text too, so a value from the data is never hidden. strings is the table the English texts come from. The Dashboard has only
// the static entries; the view passes the whole table, which adds the `resume`
// command's text (buildCardStrings).
export function cardText(labels?: unknown, strings: Readonly<Record<string, string>> = staticStrings): CardText {
  const given: Record<string, unknown> =
    labels !== null && typeof labels === 'object' && !Array.isArray(labels) ? (labels as Record<string, unknown>) : {}

  const source = (key: CardKey): string => {
    const base = strings[key] ?? ''
    if (!Object.hasOwn(given, key)) return base
    const translated = given[key]
    if (!usable(translated)) return base
    const kept = new Set(placesOf(translated))
    return placesOf(base).every((p) => kept.has(p)) ? translated : base
  }

  return {
    t: (key, values = {}) => source(key).replace(place, (m, name: string) => (Object.hasOwn(values, name) ? String(values[name]) : m)),
    node: (key, values) =>
      source(key)
        .split(/(\{\w+\})/)
        .map((part, i) => {
          const name = /^\{(\w+)\}$/.exec(part)?.[1]
          return <Fragment key={i}>{name !== undefined && Object.hasOwn(values, name) ? values[name] : part}</Fragment>
        }),
    command: (command, part) => {
      const own = command.api ? (`command.${command.api}.${part}` as CardKey) : undefined
      const text = command[part] ?? command.short
      if (!own || !Object.hasOwn(strings, own) || !Object.hasOwn(given, own)) return text
      return usable(given[own]) ? (given[own] as string) : text
    },
  }
}

export const CardTextContext = createContext<CardText>(cardText())

// useCardText is the translator of the card the component is part of.
export const useCardText = (): CardText => useContext(CardTextContext)

// The English translator, for the functions that take one and default to it.
export const englishText: CardText = cardText()

// stageWord is the word of a job's stage: the table's when it has one, else
// the code as the Worker sent it.
export function stageWord(text: CardText, code: string): string {
  const key = `job.stage.${code}`
  return Object.hasOwn(staticStrings, key) ? text.t(key as CardKey) : code
}

// waitingWord says why a job waits, from the Worker's waiting code; a code
// without words, as a later Worker may send, is shown as it is.
export function waitingWord(text: CardText, code: string): string {
  const key = `wait.${code}`
  return Object.hasOwn(staticStrings, key) ? text.t(key as CardKey) : code
}

// runStateWord is the word of a run's conclusion or status: the table's when
// it has one, else the received value with its underscores read as spaces.
export function runStateWord(text: CardText, code: string): string {
  const key = `run.state.${code}`
  return Object.hasOwn(staticStrings, key) ? text.t(key as CardKey) : code.replaceAll('_', ' ')
}
