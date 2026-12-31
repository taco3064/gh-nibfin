// The string table of the in-chat cards (the MCP App's status card, Issue
// card and delivered-trend card): every fixed text a card shows, in English,
// under a stable key (Proposal R14.35). The cards show a translation that the
// user's Claude passes in the opening tool's `labels` input, keyed by these
// keys, and fall back to the English here. The build also writes this table
// into the published view file, so the Worker can answer it through its
// `card_text` tool (its tool descriptions do not list the strings); a new
// entry is published with no other change.
//
// A `{name}` in a text stands for a value from the data (a count, a name, an
// error). A translation keeps every `{name}` its English text has.
//
// Only what a card shows belongs here: no Issue titles, repository or user
// names, error codes, tool messages or repair-record text, which are data and
// shown as written. This file has no imports because vite.config.ts loads it.

export const staticStrings = {
  // The shell of the view.
  'app.refresh': 'Refresh',
  'app.refreshing': 'Refreshing…',
  'app.inClaude': 'in Claude',
  'app.copyLink': 'Claude does not open links from here. Copy the address:',
  'app.refreshFailed': 'Refresh failed; the data shown is kept: {error}',
  'app.unreadable': 'The card could not be read: {error}',
  'app.reading': 'Reading…',
  'app.notListed': 'This Issue is no longer listed.',
  'app.back': 'Back',
  'badge.refreshOnly': 'Updates on Refresh',
  'fresh.none': 'No data yet',
  'fresh.from': 'Data from {time}',
  'fresh.stale': 'Stale: over 5 minutes old',
  'fresh.current': 'Current',
  'link.newTab': '(opens in a new tab)',
  'link.github': '(opens on GitHub in a new tab)',

  // The Nibfin stages of an Issue.
  'stage.none': 'Not in Nibfin',
  'stage.scope': 'Scope',
  'stage.shape': 'Shape',
  'stage.deliver': 'Deliver',
  'stage.done': 'Done',
  'stage.label': 'Stage',
  'stage.complete': '(completed)',
  'stage.current': '(current)',

  // The stage of a job, as the Worker names it. A code not listed is shown
  // as received.
  'job.stage.route': 'route',
  'job.stage.scope': 'scope',
  'job.stage.shape': 'shape',
  'job.stage.deliver': 'deliver',
  'job.stage.accept': 'accept',
  'job.stage.review': 'review',
  'job.stage.repair': 'repair',
  'job.stage.finish': 'finish',
  'job.stage.verify': 'verify',

  // The state of a job and why it waits.
  'job.running': 'Running',
  'job.runningOn': 'Running on {host}',
  'job.queued': 'Queued',
  'job.queuedFor': 'Queued: {reason}',
  'job.queuedOn': 'Queued on {host}',
  'job.queuedForOn': 'Queued: {reason} on {host}',
  'job.queuedAt': 'Queued on {station}: {reason}',
  'job.succeeded': 'Succeeded',
  'job.failed': 'Failed',
  'job.failedWith': 'Failed: {result}',
  'job.closed': 'Stopped: Issue closed',
  'job.on': 'on {host}',
  'job.at': 'at {time}',
  'wait.EARLIER_JOB': 'waits for an earlier job of the same Issue, commit or verification line',
  'wait.NO_HOST': 'waits for a station that may run it to connect',
  'wait.NO_FREE_SLOT': 'waits for a free job on a connected station',
  'wait.HOST_OFFLINE': 'waits for this station to come back, or to be taken back after the offline limit',
  'wait.NEXT_EVENT': 'starts with the next event the Worker handles',
  'wait.STATION_FULL': 'waits for a free place on this station',

  // The status card.
  'status.hostsOf': 'Stations of {owner}',
  'status.hosts': 'Stations',
  'status.personOf': 'Your Issues ({user})',
  'status.person': 'Your Issues',
  'status.open': 'Open Issues',
  'status.busy': 'Station jobs busy',
  'status.busyValue': '{busy} of {total}',
  'status.sharedPlaces': 'Some of these places are shared with another account.',
  'status.sharedStation': '{station}: shared with another account. Job limit of the whole station: {limit}',
  'status.sharedStationNoLimit': '{station}: shared with another account.',
  'status.moreStations': '{count} more stations share their places.',
  'status.queued': 'Queued jobs',
  'status.byStage': 'Open Issues by stage',
  'status.other': 'Other',
  'status.needs': 'Needs you',
  'status.needsCount': 'Needs you ({count})',
  'status.pausedCount': 'Paused ({count})',
  'status.noNeeds': 'No Issue needs you.',
  'status.noNeedsRead': 'No Issue that was read needs you.',
  'status.moreIssues': '{count} more. Ask in the conversation to see them.',
  'status.jobs': 'Jobs',
  'status.jobsCount': 'Running and queued jobs ({count})',
  'status.noJobs': 'No running or queued jobs.',
  'status.moreJobs': '{count} more.',
  'need.choose': 'Waiting for your choice',
  'need.pending': 'Pending',
  'need.paused': 'Paused',
  'need.failed': 'Newest Job failed',
  'manual.section': 'Only you can do',
  'manual.heading': 'Only you can do ({count})',
  'manual.ready': 'Can be done now',
  'manual.waiting': 'Waiting. Open blockers: {count}',
  'manual.dependents': 'Open Issues waiting for it: {count}',
  'bar.summary': '{label}: {segments}',
  'bar.segment': '{label} {count}',

  // Notes that name what was not read.
  'note.repoUnread': 'The Issues of {repo} were not read.',
  'note.jobsUnread': 'The Jobs of some Issues were not read, so a failed Job may be missing here.',
  'note.recordsUnread': 'Some repair records could not be read: {error}',
  'note.issuesFailed': 'Issues could not be read: {error}',
  'note.truncated': 'The list may be incomplete: not every Issue was read.',
  'note.queueUnread': 'The queue was not read: {error}',
  'note.lastJob': 'The last Job could not be read: {error}',
  'note.stations': 'The stations could not be read: {error}',
  'note.someJobs': 'Some jobs were not read: {error}',
  'note.runningUnread': 'The running and queued jobs were not read.',
  'note.manualUnread': 'Your manual Issues were not read: {error}',
  'note.manualTruncated': 'More manual Issues may exist than were read.',

  // The Issue card.
  'issue.paused': 'Paused',
  'issue.blockers': 'Open blockers:',
  'issue.blockersAtLeast': 'at least {count}',
  'issue.blockersFailed': 'could not be read: {error}',
  'issue.blockersUnread': 'not read',
  'issue.jobs': 'Jobs',
  'issue.jobsFailed': 'Jobs could not be read in full: {error}',
  'issue.jobsUnread': 'Finished jobs were not read.',
  'issue.noJobs': 'No running or recent jobs.',
  'issue.answerUnread': 'An answer was sent, but the Issue could not be read again. Use Refresh before answering again.',
  'issue.answerSent': 'An answer was sent. Reading the Issue again…',
  'issue.pendingUnread': 'Why this Issue is pending was not read: {error}',
  'issue.pendingUnreadNoError': 'Why this Issue is pending was not read.',
  'issue.pendingComment': 'Pending comment',
  'issue.continue': 'Nothing here runs from this card. When you have done this, continue in the conversation.',
  'run.legend': 'Run colors',
  'run.bars': 'Recent runs of #{number}, oldest first',
  'run.succeeded': 'Succeeded',
  'run.failed': 'Failed',
  'run.skipped': 'Skipped or cancelled',
  'run.running': 'Running',
  'run.state.success': 'success',
  'run.state.failure': 'failure',
  'run.state.stopped': 'stopped',
  'run.state.running': 'running',
  'needsPerson.label': 'Needs a person',
  'needsPerson.heading': 'Needs a person: Nibfin did not do these',
  'needsPerson.note': 'Nibfin’s note',

  // The repair record of a pending Issue and its answer.
  'repair.title': 'Repair #{number}',
  'repair.choose': 'Waiting for your choice',
  'repair.act': 'Needs your action',
  'repair.repairing': 'Repairing',
  'repair.unknown': 'Unknown repair state {state}',
  'repair.why': 'Why it stopped',
  'repair.did': 'Nibfin did',
  'repair.links': 'Links',
  'repair.record': 'Repair record',
  'repair.noRecord': 'No repair record',
  'repair.noRunRecord': 'No run record named',
  'repair.latestRun': 'Latest run',
  'repair.runsFailed': 'Runs could not be read: {error}',
  'repair.runsUnread': 'Runs not read',
  'repair.noRuns': 'No runs',
  'repair.boundary':
    'Choosing this lets Nibfin change only the Issue text and Blocked by. Any step beyond that, such as adding a label, running CI, closing the Issue or opening a PR, is yours to do.',
  'repair.recommended': 'Recommended',
  'repair.changes': 'Nibfin changes the Issue:',
  'repair.next': 'What happens next',
  'repair.issue': 'Issue',
  'repair.options': 'Suggested options',
  'repair.pickOne': 'Pick one, or reply in your own words below.',
  'repair.or': 'or',
  'repair.reply': 'Reply in your own words',
  'repair.replyExample': 'For example: keep option 2, but leave the old attachments for a later Issue.',
  'repair.replyOn':
    'Your reply is sent instead of an option, as one comment posted exactly as written. You see the comment before it is sent.',
  'repair.replyOff':
    'Posted as written, as one comment on the Issue; Nibfin’s next Shape run reads it. Leave it empty to send the picked option.',
  'repair.todo': 'What to do',
  'repair.steps': 'Steps',
  'repair.bug': 'Bug report',
  'repair.bugHeading': 'Report it to Nibfin',
  'repair.fileAt': 'File it at',
  'repair.copy': 'Copy',
  'repair.copied': 'Copied',
  'repair.copyFailed': 'Copy failed: select the text',
  'repair.copyAria': 'Copy {what}',
  'repair.copiedAria': 'Copied {what}',
  'repair.stepCommand': 'the command of step {number}',
  'repair.bugBody': 'the bug report',
  'repair.previewReply': 'Preview reply',
  'repair.sendReply': 'Send reply',
  'repair.reason.write': 'Answering needs write permission on the repository.',
  'repair.reason.noOptions': 'The repair record lists no options.',
  'repair.reason.reading': 'Reading the commands…',
  'repair.reason.commandsFailed': 'Commands could not be loaded: {error}',
  'repair.reason.noResume': 'The server offers no resume command.',
  'repair.reason.noOption': 'The server’s resume command takes no option.',
  'repair.reason.noReply': 'The server’s resume command takes no reply; upgrade gh-nibfin.',

  // The answer as it runs on the Issue card.
  'op.about': 'About this command',
  'op.steps': 'Steps',
  'op.step.inputs': 'Inputs',
  'op.step.preview': 'Preview',
  'op.step.progress': 'Progress',
  'op.step.readBack': 'Read-back',
  'op.cancel': 'Cancel',
  'op.close': 'Close',
  'op.submit': 'Submit',
  'op.planningButton': 'Planning…',
  'op.applyingButton': 'Applying…',
  'op.applyingInline': 'Applying. The result is shown here once it is read back.',
  'op.planning': 'Planning',
  'op.planningTitle': 'Planning the preview:',
  'op.planningElapsed': '{seconds} so far. Nothing is applied while it is planned.',
  'op.seconds': '{count} s',
  'op.changes.one': '{count} item changes',
  'op.changes.other': '{count} items change',
  'op.kept': '{count} already in place',
  'op.noApply': 'Nothing is applied until you confirm.',
  'op.itemsPlanned': 'Planned items',
  'op.itemsApplying': 'Items',
  'op.itemsReadBack': 'Items read back',
  'op.noItems': 'The plan lists no items.',
  'op.notes': 'Notes',
  'op.waiting': 'Waiting',
  'op.noChange': 'No change needed',
  'op.confirmed': 'Confirmed',
  'op.notConfirmed': 'Not confirmed',
  'op.state': 'State:',
  'op.becomes': 'becomes',
  'op.unknown': 'unknown',
  'op.readBack': 'Read back:',
  'op.noState': 'no state',
  'op.notReadBack': 'Not read back',
  'op.preview': 'Preview',
  'op.apply': 'Apply',
  'summary.unknown': 'The outcome is unknown: the apply ended without a result. Read the status again to see what changed.',
  'summary.failed': 'Failed. The items were not read back.',
  'summary.notConfirmed': 'Not confirmed: {confirmed} of {total} items confirmed by the read-back.',
  'summary.confirmedNone': 'Confirmed by the read-back.',
  'summary.confirmedOne': 'Confirmed: the item was read back.',
  'summary.confirmedAll': 'Confirmed: all {count} items were read back.',
  'step.comment': 'comment',
  'step.removeLabel': 'remove label',
  'step.labelTarget': '{item} on {target}',
  'error.noRef': 'the preview gave no ref to confirm',
  'error.planGone': 'the preview is gone; preview again',
  'error.toolFailed': 'the tool failed',

  // The delivered-trend card.
  'delivered.title': 'Delivered',
  'delivered.titleOf': 'Delivered, {period}',
  'delivered.notRead': 'Not read',
  'delivered.numberNotRead': 'Not read yet',
  'delivered.none': 'No deliveries',
  'delivered.noRepos': '{count} delivered; repositories not read',
  'delivered.legend': 'Delivered per repository',
  'delivered.incomplete': 'Marked days were not read completely; their counts are what was read.',
  'delivered.others': '{count} other repositories',
  'delivered.project': 'Project {project}',
  'delivered.all': 'All your repositories',
  'delivered.day': '{date}: {summary}',
  'delivered.today': 'today',
  'delivered.dayCount': '{count} delivered',
  'delivered.dayUnread': 'delivered count not read',
  'delivered.dayIncomplete': 'not read completely',
  'delivered.noteCounts': 'The delivered counts were not read.',
  'delivered.noteDays': 'Some days were not read.',
  'delivered.noteTotal': 'The period total was not read.',
  'delivered.noteRepos': 'The totals per repository were not read.',
  'delivered.noteEveryDay': 'Not every day was read completely.',
} as const

// Command is the part of the CLI's command definition the table reads.
interface CommandText {
  path: string
  short: string
  long?: string
}

// The answer shows the `resume` command's own text ("About this command").
// Its English comes from the CLI's command definition, so it is never copied
// by hand and cannot drift from it.
export type CardKey = keyof typeof staticStrings | 'command.resume.short' | 'command.resume.long'

export type CardStrings = Record<CardKey, string>

// buildCardStrings is the whole table: the static entries plus the `resume`
// entries of commands. The runtime and the build both call it with the same
// command definition.
export function buildCardStrings(commands: readonly CommandText[]): CardStrings {
  const resume = commands.find((c) => c.path === 'resume')
  return {
    ...staticStrings,
    'command.resume.short': resume?.short ?? '',
    'command.resume.long': resume?.long ?? resume?.short ?? '',
  }
}
