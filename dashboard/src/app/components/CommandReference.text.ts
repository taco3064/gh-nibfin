import type { Command } from '@/lib/operation'
import type { RootContent } from 'mdast'

import { referenceOf, rootCommand, type CommandEntry } from '@/app/lib/cli-reference'
import { code, codeBlock, heading, link, list, paragraph, serialize, strong, table, type Inline } from '@/app/llms/md'

const named = (path: string) => code(`${rootCommand} ${path}`)

const values = (allowed: string[]): Inline => allowed.flatMap((v, i) => (i > 0 ? [', ', code(v)] : [code(v)]))

/** The command index: one linked line per command, in the CLI's order. */
export const commandIndexText = ({ commands }: { commands: readonly Command[] }, { pageUrl }: { pageUrl: string }) =>
  serialize([
    list(referenceOf(commands).map((e) => [link(named(e.path), `${pageUrl}#${e.slug}`), `: ${e.short}.`])),
  ])

function entryBlocks(e: CommandEntry, pageUrl: string): RootContent[] {
  const start: RootContent[] = [
    heading(2, `${rootCommand} ${e.path}`, e.slug),
    ...(e.lead ? [paragraph(strong('In this section')), paragraph(e.lead)] : []),
  ]
  if (e.subcommands.length > 0) {
    return [...start, list(e.subcommands.map((s) => [link(named(s.path), `${pageUrl}#${s.slug}`), `: ${s.short}.`]))]
  }
  const args = e.args.map((a): Inline[] => [
    code(a.name),
    [a.required ? 'required' : 'optional', ...(a.repeatable ? ['one or more'] : [])].join(', '),
    a.allowed.length ? values(a.allowed) : 'Any value',
  ])
  const flags = e.flags.map((f): Inline[] => [
    code(f.value ? `${f.name} ${f.value}` : f.name),
    f.type,
    f.defaultValue,
    f.required ? 'yes' : 'no',
    f.usage,
    values(f.allowed),
  ])
  return [
    ...start,
    codeBlock(e.usage.join(' ')),
    ...(e.more.length ? [paragraph(['More about ', named(e.path), ':']), ...e.more.map((p) => paragraph(p))] : []),
    heading(3, 'Arguments', `${e.slug}-arguments`),
    args.length ? table(['Argument', 'Required', 'Values'], args) : paragraph('No arguments.'),
    heading(3, 'Flags', `${e.slug}-flags`),
    flags.length ? table(['Flag', 'Type', 'Default', 'Required', 'Description', 'Allowed values'], flags) : paragraph('No flags.'),
  ]
}

/** Every command's section, with the headings and anchors the page renders. */
export const commandReferenceText = ({ commands }: { commands: readonly Command[] }, { pageUrl }: { pageUrl: string }) =>
  serialize(referenceOf(commands).flatMap((e) => entryBlocks(e, pageUrl)))
