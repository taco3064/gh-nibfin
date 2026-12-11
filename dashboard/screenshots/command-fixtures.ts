// Fictional entries of GET /api/commands for the screenshot specs, in its
// shape: each command with its flags and positional arguments, and the request
// field each one fills (the argument schema of #347).

const providerArg = { name: 'provider', required: true, repeatable: false, allowed: ['claude', 'codex'], param: 'provider' }
const yes = { name: 'yes', shorthand: 'y', type: 'bool', default: 'false', usage: 'apply without asking for confirmation', required: false }
const json = { name: 'json', shorthand: '', type: 'bool', default: 'false', usage: 'print the result as JSON', required: false }
const repo = {
  name: 'repo',
  shorthand: 'R',
  type: 'string',
  default: '',
  usage: 'the repository as [HOST/]OWNER/REPO (default: the current directory)',
  required: false,
  param: 'repo',
}

export const commands = [
  {
    path: 'station add',
    api: 'station-add',
    short: 'Add a provider to your station and set its concurrent jobs and resource budget',
    long: 'Add a provider to your station.\n\nThe machine starts when it is stopped, and the provider login is created when it is missing.',
    flags: [
      { name: 'code', shorthand: '', type: 'string', default: '', usage: 'one-time registration code of an installation\'s admin: after making sure the provider is on the station, register the station in that installation for verification jobs', required: false, param: 'code' },
      { name: 'dedicated', shorthand: '', type: 'bool', default: 'false', usage: 'this host only runs Nibfin: set no memory limit', required: false, param: 'dedicated' },
      { name: 'jobs', shorthand: '', type: 'string', default: '', usage: 'the station\'s concurrent jobs, a COUNT from 1 to 64 or auto; without the flag the current count is kept, and a new station\'s is automatic', required: false, param: 'jobs' },
      { name: 'memory', shorthand: '', type: 'string', default: '', usage: 'memory budget of this machine, SIZE (such as 12G) or auto; without the flag the current one is kept', required: false, param: 'memory' },
      {
        name: 'verification-jobs',
        shorthand: '',
        type: 'int',
        default: '',
        usage: 'verification jobs the station runs at once, apart from the concurrent jobs (default 1 on a new station; without the flag the current count is kept)',
        required: false,
        param: 'verificationJobs',
      },
      yes,
      json,
    ],
    args: [providerArg],
  },
  {
    path: 'station remove',
    api: 'station-remove',
    short: 'Remove a provider from your station',
    long: '',
    flags: [
      {
        name: 'delete-login',
        shorthand: '',
        type: 'bool',
        default: 'false',
        usage: 'also delete the provider login once no job of it remains',
        required: false,
        param: 'deleteLogin',
      },
      yes,
      json,
    ],
    args: [providerArg],
  },
  {
    path: 'login',
    api: 'login',
    short: 'Log in to a provider for your station',
    long: '',
    flags: [json],
    args: [{ ...providerArg, required: false }],
  },
  { path: 'init', api: 'init', short: 'Set up a repository for Nibfin', long: '', flags: [repo, yes, json], args: [] },
  { path: 'upgrade', api: 'upgrade', short: 'Upgrade the Nibfin workflows of a repository', long: '', flags: [repo, yes, json], args: [] },
  {
    path: 'dashboard',
    short: 'Start the local Dashboard',
    long: '',
    flags: [{ name: 'port', shorthand: '', type: 'int', default: '0', usage: 'port', required: false }],
    args: [],
  },
]

// resume with its --option and --reply flags, as the CLI defines it
// (src/app/data/commands.json). The Issue element spec adds it to the
// schema; the operation dialog harness lists only commands.
export const resumeCommand = {
  path: 'resume',
  api: 'resume',
  short: 'Resume Nibfin work on Issues',
  long: 'Resume Nibfin work on Issues.\n\nWith --option N it answers the options of the repair record on one pending Issue.',
  flags: [
    {
      name: 'option',
      shorthand: '',
      type: 'int',
      default: '0',
      usage: "answer the repair record's options with option N (one Issue)",
      required: false,
      param: 'option',
    },
    {
      name: 'reply',
      shorthand: '',
      type: 'string',
      default: '',
      usage: 'answer the repair record in your own words; posted as written (one Issue)',
      required: false,
      param: 'reply',
    },
    repo,
  ],
  args: [{ name: 'issue', required: true, repeatable: true, param: 'issues' }],
}

// setup with its --org flag, as the CLI defines it
// (src/app/data/commands.json). The setup spec adds it to the schema.
export const setupCommand = {
  path: 'setup',
  api: 'setup',
  short: 'Install the Nibfin App',
  long: 'Install the Nibfin App, which the Nibfin owner runs, on the current gh account, or with\n--org on an organization you are an active admin of. setup creates no App and no Worker and\nsigns in to no other service.\n\nsetup opens the App\'s install page: choose the account, choose the repositories it covers,\nthen click Install. It waits up to 15 minutes for the installation, reading it back through\nthe Nibfin Worker every few seconds; Ctrl-C stops only the wait. It then prints the account,\nthe repositories covered and any permission or event the installation has yet to accept,\nwith the link where its admin accepts them. Without the installation the install item is not\nconfirmed: finish installing and run setup again. When the App is already installed, running\nsetup again only reports.\n\nTo read the installation back, setup authorizes the Nibfin App for your account the first\ntime: it shows a code and opens GitHub\'s device page, where you enter it. Authorize as the\naccount gh is signed in as; another account is refused and nothing is stored. The token, which\ncan do only what the App may do, is kept on this machine in a file with mode 0600 and\nrefreshed when it expires; when it can no longer be refreshed, the code is shown again. Your\ngh login token is never sent to the Nibfin Worker.',
  flags: [
    {
      name: 'org',
      shorthand: '',
      type: 'string',
      default: '',
      usage: 'install the App on this organization, which you are an active admin of (default: your account)',
      required: false,
      param: 'org',
    },
    yes,
  ],
  args: [],
}
