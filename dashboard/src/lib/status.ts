// Status data types: the parts of `gh nibfin status --json` the Dashboard
// reads. They mirror schema/status.schema.json ($defs status.PersonView,
// status.RepoView, status.RepoIssues, status.RepoImage, status.LatestImage,
// status.Issue, status.Repair, status.RepairOption, status.RepairStep,
// status.RepairBugReport, status.Blocker, status.Run, status.NibfinRepo,
// status.NibfinRun, status.PullRequest, status.NibfinReport,
// status.WorkerReport, status.WorkerQueue, status.WorkerHost,
// status.WorkerRecord, status.WorkerJob, status.WorkerDiagnostic,
// status.Registration, status.IssueJob, op.HostReport, op.HostInfo, op.MemoryReport, op.ProviderReport, op.RunnersReport,
// op.RunnerState, op.NibfinHostReport, op.HostLink, op.HostSlot,
// op.HostJobReport and op.Error); follow that file when it changes.

import type { ApiError } from '@/lib/session'

export type { ApiError }

// Blocker is an Issue GitHub lists as blocking another (status.Blocker).
export interface Blocker {
  // repo is OWNER/REPO.
  repo: string
  number: number
  title: string
  // state is GitHub's OPEN or CLOSED.
  state: string
  url: string
}

// Run is one Nibfin Actions run of an Issue (status.Run).
export interface Run {
  // repo is the OWNER/REPO the run belongs to.
  repo: string
  name: string
  workflow: string
  status: string
  // conclusion is null while the run has not finished.
  conclusion: string | null
  createdAt: string
  // url links the run on GitHub; empty for a Nibfin job the page made a
  // run of (jobRun), which links its local log through jobId instead.
  url: string
  jobId?: string
}

// RepairState is the repair state of a pending Issue (Proposal R9.52):
// repairing while Core's repair stage works on it, choose while options wait
// for a person's choice, act when a person follows the advice or no record
// covers the stop.
export type RepairState = 'repairing' | 'choose' | 'act'

// RepairOption is one numbered option of a choose record
// (status.RepairOption); resume --option N answers it.
export interface RepairOption {
  number: number
  title: string
  consequence: string
  // issueChange is how the Issue changes when this option is chosen.
  issueChange: string
  recommended: boolean
}

// RepairStep is one follow-up step, with a link or a command to run
// (status.RepairStep).
export interface RepairStep {
  text: string
  link?: string
  command?: string
}

// RepairBugReport is what to file at Nibfin for a Nibfin process error
// (status.RepairBugReport).
export interface RepairBugReport {
  url: string
  title: string
  body: string
}

// Repair is the repair state of a pending Issue, read from Core's repair
// record (status.Repair). Its text is partly written by an agent: it is
// shown only as text.
export interface Repair {
  state: RepairState
  // reason is one line: the record's, or why there is none.
  reason: string
  category?: string
  // done is what the repair stage did.
  done?: string
  advice?: string
  options?: RepairOption[]
  steps?: RepairStep[]
  bugReport?: RepairBugReport
  // record links the repair record comment; empty when no record covers
  // the stop.
  record?: string
}

// NeedsPerson is what Core's choice comment lists as not applied after a
// decision on a repair record (status.NeedsPerson): parts such as a label,
// CI or closing the Issue, which Nibfin did not do. The items are written
// by an agent: they are shown only as text.
export interface NeedsPerson {
  // comment links Core's choice comment.
  comment: string
  items: string[]
}

// StatusIssue is one Issue of the status data (status.Issue). runs and
// blockedBy are optional here: a value missing from the data, with no error,
// was not read, which is never the same as none.
export interface StatusIssue {
  number: number
  title: string
  url: string
  labels: string[] | null
  pause: boolean
  pending: boolean
  pendingComment?: string
  pendingCommentError?: ApiError
  // repair is set only for a pending Issue whose comments were read.
  repair?: Repair
  // needsPerson are the parts of a repair decision Core did not apply and
  // left for a person, while its choice comment lists them.
  needsPerson?: NeedsPerson
  createdAt: string
  blockedBy?: Blocker[] | null
  blockedByError?: ApiError
  runs?: Run[] | null
  runsError?: ApiError
  runsTruncated?: boolean
  // jobs are, on the Worker path only, the Issue's Nibfin jobs, newest
  // first; jobsError says why records may be missing.
  jobs?: IssueJob[] | null
  jobsError?: ApiError
}

// IssueJob is one Nibfin job of an Issue (status.IssueJob): a running or
// held job of this host's nibfin-host, whose id opens its log, or a record
// the Worker kept for 24 hours (done).
export interface IssueJob {
  stage: string
  state: 'running' | 'held' | 'done'
  // result is a done job's success or failure code; code a held job's.
  result?: string
  code?: string
  host?: string
  startedAt: string
  endedAt?: string
  id?: string
}

// RepoPermission is the current account's permission on one repository:
// repos[].permission in the person view, the top-level permission in the
// repository view. null means GitHub returned none.
export interface RepoPermission {
  permission: string | null
  permissionError?: ApiError
  // permissionLoading is the page's own: the permission is still being
  // read in a partial read. It is never in the status data.
  permissionLoading?: boolean
}

// LatestImage is the newest Nibfin image release (status.LatestImage).
export interface LatestImage {
  ref?: string
  error?: ApiError
}

// RepoImage is the image a repository's Nibfin workflows pin
// (status.RepoImage). set is execution, peer or none; it is omitted with an
// error. latest is null when it could not be compared.
export interface RepoImage {
  set?: string
  ref: string | null
  latest: boolean | null
  error?: ApiError
}

// RepoIssues is one repository of the person view (status.RepoIssues).
export interface RepoIssues extends RepoPermission {
  // repo is OWNER/REPO.
  repo: string
  // image is absent on the Worker path, where repositories pin no image.
  image?: RepoImage
  issues: StatusIssue[] | null
}

// RunnerState is one Runner slot on this host (op.RunnerState).
export interface RunnerState {
  slot: string
  provider: string
  name?: string
  repo?: string
  configured: boolean
  unit: boolean
  enabled: boolean
  active: boolean
  listed: boolean
  status?: string
  busy: boolean
}

// RunnersReport is the Runner slots of this host (op.RunnersReport).
export interface RunnersReport {
  // repo is the OWNER/REPO the Runners serve, when one is read.
  repo?: string
  runners: RunnerState[] | null
  error?: ApiError
  githubError?: ApiError
  // githubNeedsAdmin is set when GitHub's Runner list was not read
  // because the gh login is not admin of repo.
  githubNeedsAdmin?: boolean
}

// HostInfo is the runner host (op.HostInfo). machine and vmType are empty
// on the local Linux host.
export interface HostInfo {
  describe?: string
  machine?: string
  vmType?: string
  running?: boolean
  error?: ApiError
}

// MemoryReport is the runner host's memory from /proc/meminfo, in kB
// (op.MemoryReport).
export interface MemoryReport {
  totalKB: number
  availableKB: number
  error?: ApiError
}

// ProviderReport is one provider's login on the host (op.ProviderReport).
export interface ProviderReport {
  provider: string
  loggedIn: boolean
  error?: ApiError
}

// HostReport is the parts of op.HostReport the Dashboard reads.
export interface HostReport {
  host: HostInfo
  memory: MemoryReport
  runners: RunnersReport
  providers: ProviderReport[] | null
  // nibfinHost is this host's nibfin-host, read on the Worker path only.
  nibfinHost?: NibfinHostReport
}

// HostLink is nibfin-host's connection to its Worker (op.HostLink): state
// is connecting, connected or key-refused.
export interface HostLink {
  state: string
  since?: string
}

// HostSlot is one provider's slots on this host (op.HostSlot).
export interface HostSlot {
  provider: string
  total: number
  busy: number
}

// HostJob is one running or held job of nibfin-host (op.HostJobReport).
// Its id opens the job's log.
export interface HostJob {
  id: string
  repo: string
  issue?: number
  sha?: string
  stage: string
  provider?: string
  state: string
  code?: string
  startedAt: string
}

// NibfinHostReport is the gh user's nibfin-host on this host
// (op.NibfinHostReport). installed is null when the host could not be
// read.
export interface NibfinHostReport {
  installed: boolean | null
  service?: string
  image?: string
  worker?: string
  name?: string
  // link is absent while the service is not running.
  link?: HostLink
  slots: HostSlot[] | null
  jobs: HostJob[] | null
  error?: ApiError
}

// HostState is whether this host was read and has the gh user's
// nibfin-host: unknown is a host that could not be read, never one
// without nibfin-host.
export type HostState = 'present' | 'absent' | 'unknown'

// NibfinReport is how status found its data (status.NibfinReport): the
// earlier path (Actions runners and runs) or the Worker path, from this
// host's nibfin-host (source host) or the record gist (source gist).
export interface NibfinReport {
  path: 'worker' | 'earlier'
  source?: 'host' | 'gist'
  host: HostState
  hostError?: ApiError
  // note says, on the gist source, why job records are not read.
  note?: string
  error?: ApiError
  workers?: WorkerReport[] | null
}

// WorkerQueue is a Worker's queue and hosts (status.WorkerQueue).
export interface WorkerQueue {
  queued: number
  running: number
  hostsOnline: number
  hostsTotal: number
}

// WorkerHost is one host registered with a Worker (status.WorkerHost).
export interface WorkerHost {
  name: string
  login?: string
  online: boolean
  slots: Record<string, number> | null
  busy: number
}

// WorkerRecord is one job a Worker finished in the last 24 hours
// (status.WorkerRecord). result is success or the failure's code.
export interface WorkerRecord {
  repo: string
  issue?: number
  sha?: string
  stage: string
  host: string
  startedAt: string
  endedAt: string
  result: string
}

// WorkerJob is one job in a Worker's queue (status.WorkerJob), about an Issue
// or a commit. host and online come with a running job; waiting is the code
// of why a job waits, which a later Worker may add to.
export interface WorkerJob {
  repo: string
  issue?: number
  sha?: string
  stage: string
  state: 'queued' | 'running'
  host?: string
  online?: boolean
  waiting?: string
}

// WorkerDiagnostic is something a Worker found wrong in a registered
// repository's settings (status.WorkerDiagnostic).
export interface WorkerDiagnostic {
  repo: string
  code: string
  message: string
}

// Registration is one repository registered with a Worker
// (status.Registration).
export interface Registration {
  repo: string
  by?: string
  at?: string
  worker: string
}

// WorkerReport is one Worker status read (status.WorkerReport). hosts,
// records, jobs and diagnostics come with the host key, on the host source
// only; an earlier Worker sends no jobs or diagnostics.
export interface WorkerReport {
  url: string
  owner?: string
  ownerType?: string
  queue?: WorkerQueue
  queueError?: ApiError
  hosts?: WorkerHost[] | null
  records?: WorkerRecord[] | null
  statusError?: ApiError
  jobs?: WorkerJob[]
  diagnostics?: WorkerDiagnostic[]
  // jobsError says that invalid jobs or diagnostics were left out.
  jobsError?: ApiError
  repos: Registration[] | null
  reposError?: ApiError
}

// NibfinRepo is one of the account's repositories whose default branch has
// nibfin-issue.yml (status.NibfinRepo).
export interface NibfinRepo {
  // repo is OWNER/REPO, without the host; the host is the read's.
  repo: string
  url: string
  visibility: string
  permission: string | null
  // execution is true for the repository this host's Runners serve.
  execution: boolean | null
}

// PullRequest is a pull request reference (status.PullRequest).
export interface PullRequest {
  number: number
  url: string
}

// NibfinRun says whether a Nibfin run succeeded after nibfin-issue.yml last
// changed on the default branch (status.NibfinRun).
export interface NibfinRun {
  // usesNibfin is true when the default branch has nibfin-issue.yml,
  // generated or maintained by hand.
  usesNibfin: boolean
  // commit is the newest commit that changed the file on the default
  // branch, pr its merged PR when there is one, and changedAt the PR's merge
  // time, or else the commit's committer time.
  commit?: string
  pr?: PullRequest
  changedAt?: string
  succeeded: boolean
  // run is the URL of the successful run, at its creation time.
  run?: string
  at?: string
  error?: ApiError
}

// RepoView is the result of the status read of one repository
// (status.RepoView).
export interface RepoView extends RepoPermission {
  schemaVersion?: number
  nibfin?: NibfinReport
  host: HostReport
  latestImage: LatestImage
  // repo is HOST/OWNER/REPO.
  repo: string
  // image and nibfinRun are the earlier path's.
  image?: RepoImage
  issues: StatusIssue[] | null
  issuesError?: ApiError
  nibfinRun?: NibfinRun
  // registered, registration and lastJob are the Worker path's (R5.49):
  // registered is absent when it could not be read (registeredError).
  registered?: boolean
  registration?: Registration
  registeredError?: ApiError
  lastJob?: WorkerRecord
  lastJobError?: ApiError
  // nibfinRepos are on the host of repo.
  nibfinRepos: NibfinRepo[] | null
  nibfinReposError?: ApiError
}

// repoHost returns the host of a HOST/OWNER/REPO value, or '' without one.
export function repoHost(repo: string): string {
  const parts = repo.split('/')
  return parts.length >= 3 ? parts[0] : ''
}

// ownerRepo returns the OWNER/REPO of a HOST/OWNER/REPO value.
export function ownerRepo(repo: string): string {
  const parts = repo.split('/')
  return parts.length >= 3 ? parts.slice(1).join('/') : repo
}

// PersonView is the result of the status read without a repository
// (status.PersonView).
export interface PersonView {
  schemaVersion?: number
  nibfin?: NibfinReport
  host: HostReport
  latestImage: LatestImage
  githubHost: string
  user?: string
  userError?: ApiError
  repos: RepoIssues[] | null
  truncated: boolean
  issuesError?: ApiError
  // nibfinRepos are on githubHost.
  nibfinRepos: NibfinRepo[] | null
  nibfinReposError?: ApiError
}

// CurrentJob is the Job a Runner runs now (status.CurrentJob). repo, issue
// and issueUrl are set only for a valid OWNER/REPO and number; stage only
// when it came from a run title.
export interface CurrentJob {
  repo?: string
  issue?: number
  issueUrl?: string
  stage?: string
  url?: string
  startedAt?: string
  source: 'github' | 'container'
}

// Period is one job's busy time on a Runner, clipped to the window; end is
// absent while the job runs (status.Period).
export interface Period {
  start: string
  end?: string
  failed: boolean
  repo?: string
  issue?: number
  issueUrl?: string
  stage?: string
  url?: string
}

// SlotActivity is one Runner slot's current Job and busy periods
// (status.SlotActivity).
export interface SlotActivity {
  slot: string
  provider: string
  name?: string
  current?: CurrentJob
  periods: Period[]
}

// ContainerJob is a running Job container matched to no slot
// (status.ContainerJob).
export interface ContainerJob {
  repo?: string
  issue?: number
  issueUrl?: string
  startedAt?: string
}

// Activity is the Runner view's activity read, GET /api/runner-activity
// (status.Activity). It is not part of status --json.
export interface Activity {
  from: string
  to: string
  repo?: string
  runners: SlotActivity[]
  slotsError?: ApiError
  jobsError?: ApiError
  containersError?: ApiError
  unattributed: ContainerJob[]
  // history is true on a full read's answer; the current part
  // (?part=current) has only the runs in progress.
  history: boolean
  // coversFrom is set when the window held more runs than GitHub lists:
  // the periods reach back only to this time.
  coversFrom?: string
}
