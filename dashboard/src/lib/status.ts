// Status data types: the parts of `gh nibfin status --json` the Dashboard
// reads. They mirror schema/status.schema.json ($defs status.PersonView,
// status.RepoView, status.RepoIssues, status.LatestImage, status.Issue,
// status.Repair, status.RepairOption, status.RepairStep,
// status.RepairBugReport, status.Blocker, status.Run, status.NibfinRepo,
// status.NibfinReport, status.WorkerReport, status.WorkerQueue,
// status.WorkerHost, status.WorkerRecord, status.WorkerJob,
// status.WorkerDiagnostic, status.Registration, status.IssueJob,
// status.SharedStation, op.HostReport, op.HostInfo, op.MemoryReport, op.BudgetReport, op.ProviderReport,
// op.NibfinHostReport, op.HostLink, op.HostSlot, op.HostJobReport and
// op.Error); follow that file when it changes.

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
  // reason is why a held job is held; only jobRun sets it.
  reason?: string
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
  // The job id of the run record the pending comment names (Proposal R4.59).
  job?: string
  // canAnswer is whether the viewer has the write permission answering a
  // choose record needs; absent when it was not read.
  canAnswer?: boolean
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
  // jobs are the Issue's Nibfin jobs, newest first; jobsError says why
  // records may be missing.
  jobs?: IssueJob[] | null
  jobsError?: ApiError
}

// IssueJob is one Nibfin job of an Issue (status.IssueJob): a running or
// held job of this host's nibfin-host, whose id opens its log, or a record
// the Worker kept for 24 hours (done).
export interface IssueJob {
  stage: string
  state: 'running' | 'held' | 'done'
  // result is a done job's success, its failure code or ISSUE_CLOSED (stopped,
  // not failed); code is a held job's.
  result?: string
  code?: string
  // reason is why this host holds a held job, when nibfin-host recorded it.
  reason?: string
  host?: string
  // startedAt is absent for a job of the Worker's queue, which gives none.
  startedAt?: string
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

// RepoIssues is one repository of the person view (status.RepoIssues).
export interface RepoIssues extends RepoPermission {
  // repo is OWNER/REPO.
  repo: string
  issues: StatusIssue[] | null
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
  // budget is absent when the host's memory was not read, and in the data of
  // an earlier gh nibfin.
  budget?: BudgetReport
  error?: ApiError
}

// BudgetReport is the memory budget of the station's jobs and its use, in kB
// (op.BudgetReport). kind is slice, dedicated, machine or none; with an error
// the numbers were not read and mean nothing.
export interface BudgetReport {
  kind: string
  limitKB: number
  usedKB: number
  // slice is the systemd slice's name, for slice and dedicated.
  slice?: string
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
  providers: ProviderReport[] | null
  // nibfinHost is this host's nibfin-host.
  nibfinHost?: NibfinHostReport
}

// HostLink is nibfin-host's connection to its Worker (op.HostLink): state
// is connecting, connected or key-refused.
export interface HostLink {
  state: string
  since?: string
}

// HostSlot is one provider's entry in the older form (op.HostSlot): the
// station's total, which its providers share, and the provider's busy count.
export interface HostSlot {
  provider: string
  total: number
  busy: number
}

// HostSlotCount is a number of concurrent jobs or of verification jobs and
// how many of them are busy (op.HostSlotCount).
export interface HostSlotCount {
  total: number
  busy: number
}

// HostJob is one running, held or waiting job of nibfin-host (op.HostJobReport).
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
  // reason is why a held job is held, when nibfin-host recorded it.
  reason?: string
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
  // shared is the station's concurrent jobs, which its providers share;
  // absent without a provider. jobsAuto says the total follows the resource
  // budget.
  shared?: HostSlotCount
  jobsAuto?: boolean
  slots: HostSlot[] | null
  // verification is absent when nibfin-host reports none.
  verification?: HostSlotCount
  jobs: HostJob[] | null
  // waitingJobs are held by the station but not started, for want of a free
  // place; absent when there is none.
  waitingJobs?: HostJob[]
  error?: ApiError
}

// HostState is whether this host was read and has the gh user's
// nibfin-host: unknown is a host that could not be read, never one
// without nibfin-host.
export type HostState = 'present' | 'absent' | 'unknown'

// NibfinReport is how status found its data (status.NibfinReport): from
// this host's nibfin-host (source host) or without a station here (source
// gist, a value that keeps its name for the format).
export interface NibfinReport {
  path: 'worker'
  source?: 'host' | 'gist'
  host: HostState
  hostError?: ApiError
  // note says, on the gist source, why job records are not read.
  note?: string
  error?: ApiError
  // build is the commit the Nibfin Worker was built from.
  build?: string
  buildError?: ApiError
  workers?: WorkerReport[] | null
}

// WorkerQueue is a Worker's queue and hosts (status.WorkerQueue).
export interface WorkerQueue {
  queued: number
  running: number
  hostsOnline: number
  hostsTotal: number
  // shared is the concurrent jobs of the online stations.
  shared?: HostSlotCount
  // verification is absent when the Worker reports none.
  verification?: HostSlotCount
  // sharedStations are the online stations whose places another account
  // shares.
  sharedStations?: SharedStation[]
}

// SharedStation is a station whose places another account shares
// (status.SharedStation): shared is this account's jobs on it, jobLimit the
// limit of the whole station over all accounts.
export interface SharedStation {
  name: string
  login?: string
  shared?: HostSlotCount
  jobLimit?: number
}

// WorkerHost is one host registered with a Worker (status.WorkerHost).
export interface WorkerHost {
  name: string
  login?: string
  online: boolean
  slots: Record<string, number> | null
  // shared is the station's concurrent jobs.
  shared?: HostSlotCount
  busy: number
  // verification is the host's number of verification slots.
  verification?: number
  // jobLimit is the whole station's job limit and sharesPlaces whether another
  // account shares its places; absent when the Worker does not say.
  jobLimit?: number
  sharesPlaces?: boolean
}

// WorkerRecord is one job a Worker finished in the last 24 hours
// (status.WorkerRecord). result is success, the failure's code or ISSUE_CLOSED
// (stopped, not failed). A verify job has neither issue nor sha.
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
// or a commit; a verify job has neither and is about its repository only. host and online come with a running job; waiting is the code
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
  // station holds a queued job that has no free place there yet.
  station?: string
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

// WorkerReport is what status read of one installation of the Nibfin App at
// the Worker (status.WorkerReport). hosts,
// records, jobs and diagnostics come with the host key, on the host source
// only; an earlier Worker sends no jobs or diagnostics.
export interface WorkerReport {
  url: string
  installation?: number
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

// NibfinRepo is one of the account's repositories that use Nibfin
// (status.NibfinRepo).
export interface NibfinRepo {
  // repo is OWNER/REPO, without the host; the host is the read's.
  repo: string
  url: string
  visibility: string
  permission: string | null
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
  issues: StatusIssue[] | null
  issuesError?: ApiError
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
