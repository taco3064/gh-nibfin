package status

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
	ws "github.com/taco3064/gh-nibfin/internal/setup"
)

// This file routes status between the earlier sources (Actions runners and
// runs, nibfin-issue.yml) and the Nibfin Worker route (Proposal R5.43–R5.50,
// R5.89, R5.90), and reads the Worker side of the latter. Accounts without
// setup and without nibfin-host on this host keep the earlier sources.
// With a test profile status always takes the Worker route: the earlier
// sources belong to no profile.
//
// status never signs in to Cloudflare: with the gh user's nibfin-host here
// it reads the Worker its settings name with its host key; without it, the
// Workers of the gh user's record gist, only what needs no host key.

// SchemaVersion is the version of the status --json format. The format
// before it was versioned counts as 1.
const SchemaVersion = 2

// workerGitHub is the only GitHub host with Nibfin Workers, whose
// registrations name repositories there.
const workerGitHub = ws.GitHubHost

// The paths and sources of NibfinReport.
const (
	PathWorker  = "worker"
	PathEarlier = "earlier"
	SourceHost  = "host"
	SourceGist  = "gist"
)

// NibfinReport is how status found the data it shows: the path, the
// nibfin-host state of this host and the Workers it read.
type NibfinReport struct {
	// Path is worker (nibfin-host and the Nibfin Worker) or earlier (the
	// Actions runners and runs).
	Path string `json:"path"`
	// Source is, on the Worker path, host (this host's nibfin-host and its
	// Worker) or gist (the Workers of the gh user's record gist).
	Source string `json:"source,omitempty"`
	// Host is present, absent or unknown: whether this host was read and
	// has the gh user's nibfin-host. HostError says why it is unknown.
	Host      string    `json:"host"`
	HostError *op.Error `json:"hostError,omitempty"`
	// Note says, on the gist source, why the job records are not read.
	Note string `json:"note,omitempty"`
	// Error is a routing or record lookup failure.
	Error *op.Error `json:"error,omitempty"`
	// Workers are the Workers read on the Worker path.
	Workers []WorkerReport `json:"workers,omitempty"`
}

// WorkerReport is one Nibfin Worker as status read it.
type WorkerReport struct {
	URL string `json:"url"`
	// Owner is the account or organization that owns it; OwnerType is
	// User or Organization.
	Owner     string `json:"owner,omitempty"`
	OwnerType string `json:"ownerType,omitempty"`
	// Queue is the Worker's queue; QueueError says why it is unknown.
	Queue      *WorkerQueue `json:"queue,omitempty"`
	QueueError *op.Error    `json:"queueError,omitempty"`
	// Hosts and Records come from GET /status with the host key, on the
	// host source only; StatusError says why they are missing.
	Hosts       []WorkerHost   `json:"hosts,omitempty"`
	Records     []WorkerRecord `json:"records,omitempty"`
	StatusError *op.Error      `json:"statusError,omitempty"`
	// Jobs are the queued and running jobs in the Worker's order and
	// Diagnostics what it found wrong in registered repositories' settings,
	// both from GET /status on the host source only. Each is absent when it
	// was not read, as from an earlier Worker, and empty when there is
	// nothing to list. JobsError says that invalid ones were left out.
	Jobs        []WorkerJob        `json:"jobs,omitzero"`
	Diagnostics []WorkerDiagnostic `json:"diagnostics,omitzero"`
	JobsError   *op.Error          `json:"jobsError,omitempty"`
	// Repos are the registered repositories (GET /repos).
	Repos      []Registration `json:"repos"`
	ReposError *op.Error      `json:"reposError,omitempty"`
}

// WorkerQueue is a Worker's queue and hosts.
type WorkerQueue struct {
	Queued      int `json:"queued"`
	Running     int `json:"running"`
	HostsOnline int `json:"hostsOnline"`
	HostsTotal  int `json:"hostsTotal"`
}

// WorkerHost is one host registered with the Worker.
type WorkerHost struct {
	Name   string `json:"name"`
	Login  string `json:"login,omitempty"`
	Online bool   `json:"online"`
	// Slots are its slots per provider while it is online.
	Slots map[string]int `json:"slots"`
	Busy  int            `json:"busy"`
}

// WorkerRecord is one job the Worker finished in the last 24 hours
// (Proposal R4.58). A job is about Issue or, when Issue is 0, a commit.
type WorkerRecord struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue,omitempty"`
	SHA   string `json:"sha,omitempty"`
	Stage string `json:"stage"`
	// Host is the name of the host that ran it.
	Host      string `json:"host"`
	StartedAt string `json:"startedAt"`
	EndedAt   string `json:"endedAt"`
	// Result is success or the failure's code.
	Result string `json:"result"`
}

// WorkerJob is one job in a Worker's queue (Proposal R5.43). A job is about
// Issue or, when Issue is 0, a commit.
type WorkerJob struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue,omitempty"`
	SHA   string `json:"sha,omitempty"`
	Stage string `json:"stage"`
	// State is queued or running.
	State string `json:"state"`
	// Host and Online name a running job's host and whether it is online;
	// both are absent for a queued job.
	Host   string `json:"host,omitempty"`
	Online *bool  `json:"online,omitempty"`
	// Waiting is the Worker's stable code of why the job waits, absent for
	// a running job that does not. Later Workers may add codes.
	Waiting string `json:"waiting,omitempty"`
}

// WorkerDiagnostic is something a Worker found wrong in a registered
// repository's settings, such as an invalid offlineRequeueMinutes
// (Proposal R7.14); Message says what is wrong and what applies instead.
type WorkerDiagnostic struct {
	Repo    string `json:"repo"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Registration is one repository registered with a Worker.
type Registration struct {
	Repo string `json:"repo"`
	By   string `json:"by,omitempty"`
	At   string `json:"at,omitempty"`
	// Worker is the URL of the Worker it is registered with.
	Worker string `json:"worker"`
}

// IssueJob is one Nibfin job of an Issue: a running or held job of this
// host's nibfin-host, whose ID names its log, or a record the Worker kept.
type IssueJob struct {
	Stage string `json:"stage"`
	// State is running or held (this host's nibfin-host) or done (a
	// Worker record).
	State string `json:"state"`
	// Result is a done job's success or failure code; Code a held job's.
	Result string `json:"result,omitempty"`
	Code   string `json:"code,omitempty"`
	// Host is the host that ran a done job.
	Host      string `json:"host,omitempty"`
	StartedAt string `json:"startedAt"`
	EndedAt   string `json:"endedAt,omitempty"`
	ID        string `json:"id,omitempty"`
}

// Tests replace these.
var (
	readCaller  = func(ctx context.Context) (op.Caller, error) { return ws.HostSide{}.Caller(ctx) }
	probeHost   = func(ctx context.Context, user int64) nibfinProbe { return realProbe{op.ProbeNibfinHost(ctx, user)} }
	listWorkers = func(ctx context.Context) ([]nibfinWorker, []string, error) {
		gh, err := ws.GitHub()
		if err != nil {
			return nil, nil, err
		}
		r, err := ws.ListRecords(ctx, gh)
		if err != nil {
			return nil, nil, err
		}
		out := make([]nibfinWorker, len(r.Workers))
		for i, w := range r.Workers {
			out[i] = w
		}
		return out, r.Invalid, nil
	}
	workerAt = func(ctx context.Context, url string) (nibfinWorker, error) {
		gh, err := ws.GitHub()
		if err != nil {
			return nil, err
		}
		return ws.WorkerAt(ctx, gh, url)
	}
)

// nibfinProbe is this host's nibfin-host read (op.NibfinHostProbe).
type nibfinProbe interface {
	State() (string, *op.Error)
	Worker() string
	Report(ctx context.Context) op.HostReport
	Key(ctx context.Context) (string, error)
}

type realProbe struct{ p *op.NibfinHostProbe }

func (r realProbe) State() (string, *op.Error)               { return r.p.State, r.p.Error }
func (r realProbe) Worker() string                           { return r.p.Worker() }
func (r realProbe) Report(ctx context.Context) op.HostReport { return r.p.Report(ctx) }
func (r realProbe) Key(ctx context.Context) (string, error)  { return r.p.Key(ctx) }

// nibfinWorker is one Worker (setup.RecordedWorker).
type nibfinWorker interface {
	URL() string
	OwnerLogin() string
	OwnerType() string
	HostStatus(ctx context.Context, key string) (ws.WorkerStatus, error)
	Live(ctx context.Context) (ws.WorkerLive, error)
	Registrations(ctx context.Context) ([]ws.Registration, error)
}

// routing is the outcome of route: the report, the gh user and what the
// Worker path reads from.
type routing struct {
	report NibfinReport
	caller op.Caller
	// callerOK is whether caller was read.
	callerOK bool
	probe    nibfinProbe
	// workers are the gist source's Workers.
	workers []nibfinWorker
}

func (rt *routing) worker() bool { return rt.report.Path == PathWorker }

// route reads the gh user, this host's nibfin-host and, when needed, the
// record gist, and decides the path. The first rule that holds decides:
// the user's nibfin-host here (source host); setup has run for the user,
// or their gist holds a record file (source gist); else the earlier path.
// With a profile the last case is the gist source too, with an error that
// says what the profile needs.
func route(ctx context.Context) *routing {
	rt := &routing{report: NibfinReport{Path: PathEarlier, Host: op.HostUnknown}}
	c, err := readCaller(ctx)
	if err != nil {
		e := op.AsError(err)
		rt.report.Error = e
		rt.report.HostError = op.AsError(op.Errorf(e.Code, "the gh user could not be read, so their nibfin-host on this host is unknown: %v", e))
		if profile.Name() != "" {
			rt.report.Path, rt.report.Source = PathWorker, SourceGist
			rt.probe = realProbe{op.UnreadNibfinHost(rt.report.HostError)}
			rt.report.Note = gistNote(rt.report.Host, rt.report.HostError)
		}
		return rt
	}
	rt.caller, rt.callerOK = c, true
	rt.probe = probeHost(ctx, c.ID)
	state, herr := rt.probe.State()
	rt.report.Host, rt.report.HostError = state, herr
	if state == op.HostPresent {
		rt.report.Path, rt.report.Source = PathWorker, SourceHost
		return rt
	}
	workers, invalid, err := listWorkers(ctx)
	prof := profile.Name()
	if err != nil && !c.SetupAccount && prof == "" {
		rt.report.Error = op.AsError(err)
		return rt
	}
	if !c.SetupAccount && len(workers)+len(invalid) == 0 && prof == "" {
		return rt
	}
	rt.report.Path, rt.report.Source = PathWorker, SourceGist
	rt.workers = workers
	rt.report.Note = gistNote(state, herr)
	switch {
	case err != nil:
		rt.report.Error = op.AsError(err)
	case len(invalid) > 0:
		rt.report.Error = op.AsError(op.Errorf(op.CodeWorkerMissing, "%s; run gh nibfin setup again to rewrite them", strings.Join(invalid, "; ")))
	case len(workers) == 0 && prof != "" && !c.SetupAccount:
		rt.report.Error = op.AsError(op.Errorf(op.CodeWorkerMissing, "the profile %s has no Nibfin App and no Worker record; run gh nibfin setup or gh nibfin runner add first", prof))
	case len(workers) == 0:
		rt.report.Error = op.AsError(op.Errorf(op.CodeWorkerMissing, "no Nibfin Worker record in your gists; run gh nibfin setup"))
	}
	return rt
}

// gistNote says why the gist source reads no job records: this host has no
// nibfin-host for the gh user, or it could not be read.
func gistNote(state string, herr *op.Error) string {
	if state == op.HostAbsent {
		return "this machine has no nibfin-host yet; run gh nibfin runner add to see the job records, the queued and running jobs and the Worker's diagnostics"
	}
	return "this machine's nibfin-host could not be read: " + herr.Error() + "; the Nibfin job records and queue details need it"
}

// noRecords is why the gist source has no job records.
func (rt *routing) noRecords() *op.Error {
	if rt.report.Host == op.HostAbsent {
		return op.AsError(op.Errorf(op.CodeHostMissing, "this machine has no nibfin-host yet, and the Nibfin job records need its host key; run gh nibfin runner add"))
	}
	code := op.CodeHostMissing
	if rt.report.HostError != nil {
		code = rt.report.HostError.Code
	}
	return op.AsError(op.Errorf(code, "%s", rt.report.Note))
}

// readWorkers reads the Workers of the Worker path into the report: on the
// host source the Worker of this host's settings with its host key, on the
// gist source every recorded Worker without it.
func (rt *routing) readWorkers(ctx context.Context) {
	rt.report.Workers = []WorkerReport{}
	if rt.report.Source == SourceHost {
		rt.report.Workers = append(rt.report.Workers, rt.hostWorker(ctx))
		return
	}
	for _, w := range rt.workers {
		wr := WorkerReport{URL: w.URL(), Owner: w.OwnerLogin(), OwnerType: w.OwnerType(), StatusError: rt.noRecords()}
		if l, err := w.Live(ctx); err != nil {
			wr.QueueError = op.AsError(err)
		} else {
			wr.Queue = &WorkerQueue{Queued: l.Queued, Running: l.Running, HostsOnline: l.HostsOnline, HostsTotal: l.HostsTotal}
		}
		wr.Repos, wr.ReposError = registrations(ctx, w)
		rt.report.Workers = append(rt.report.Workers, wr)
	}
}

// hostWorker reads the Worker this host's nibfin-host settings name.
func (rt *routing) hostWorker(ctx context.Context) WorkerReport {
	url := rt.probe.Worker()
	wr := WorkerReport{URL: url, Repos: []Registration{}}
	fail := func(err error) WorkerReport {
		e := op.AsError(err)
		wr.QueueError, wr.StatusError, wr.ReposError = e, e, e
		return wr
	}
	if url == "" {
		return fail(op.Errorf(op.CodeWorkerMissing, "this host's nibfin-host settings name no Nibfin Worker; run gh nibfin runner add"))
	}
	w, err := workerAt(ctx, url)
	if err != nil {
		return fail(err)
	}
	wr.Owner, wr.OwnerType = w.OwnerLogin(), w.OwnerType()
	wr.Repos, wr.ReposError = registrations(ctx, w)
	key, err := rt.probe.Key(ctx)
	var st ws.WorkerStatus
	if err == nil {
		st, err = w.HostStatus(ctx, key)
	}
	if err != nil {
		e := op.AsError(err)
		wr.QueueError, wr.StatusError = e, e
		return wr
	}
	q := &WorkerQueue{Queued: st.Queued, Running: st.Running, HostsTotal: len(st.Hosts)}
	for _, h := range st.Hosts {
		if h.Online {
			q.HostsOnline++
		}
		wr.Hosts = append(wr.Hosts, WorkerHost{Name: h.Name, Login: h.Login, Online: h.Online, Slots: h.Slots, Busy: h.Busy})
	}
	wr.Queue = q
	for _, r := range st.Records {
		wr.Records = append(wr.Records, WorkerRecord(r))
	}
	sort.SliceStable(wr.Records, func(i, j int) bool { return wr.Records[i].EndedAt > wr.Records[j].EndedAt })
	wr.Jobs = converted(st.Jobs, func(j ws.WorkerJob) WorkerJob { return WorkerJob(j) })
	wr.Diagnostics = converted(st.Diagnostics, func(d ws.WorkerDiagnostic) WorkerDiagnostic { return WorkerDiagnostic(d) })
	// Not StatusError, which would also mark the job records as incomplete.
	if st.InvalidItems > 0 {
		wr.JobsError = op.AsError(op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/status listed %d job(s) or diagnostic(s) with fields that are not valid; they are left out", url, st.InvalidItems))
	}
	if st.Invalid > 0 {
		wr.StatusError = op.AsError(op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/status listed %d host(s) or record(s) with fields that are not valid; they are left out", url, st.Invalid))
	}
	return wr
}

// converted is in with each item converted; nil stays nil and empty stays
// empty, which the JSON output tells apart.
func converted[A, B any](in []A, as func(A) B) []B {
	if in == nil {
		return nil
	}
	out := make([]B, len(in))
	for i, v := range in {
		out[i] = as(v)
	}
	return out
}

func registrations(ctx context.Context, w nibfinWorker) ([]Registration, *op.Error) {
	regs, err := w.Registrations(ctx)
	if err != nil {
		return []Registration{}, op.AsError(err)
	}
	out := make([]Registration, 0, len(regs))
	for _, r := range regs {
		out = append(out, Registration{Repo: r.Repo, By: r.By, At: r.At, Worker: w.URL()})
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Repo) < strings.ToLower(out[j].Repo) })
	return out, nil
}

// ReadNibfin reads the routing and the Workers of the Worker path without
// the rest of status, for the Dashboard's live updates.
func ReadNibfin(ctx context.Context) NibfinReport {
	rt := route(ctx)
	if rt.worker() {
		rt.readWorkers(ctx)
	}
	return rt.report
}

// records are the job records of the host source's Worker, and why they
// are missing.
func (n *NibfinReport) records() ([]WorkerRecord, *op.Error) {
	if n.Path != PathWorker || len(n.Workers) == 0 {
		return nil, op.AsError(op.Errorf(op.CodeWorkerMissing, "no Nibfin Worker was read"))
	}
	if n.Source != SourceHost {
		return nil, n.Workers[0].StatusError
	}
	return n.Workers[0].Records, n.Workers[0].StatusError
}

// IssueJobs are the Nibfin jobs of repo#number, newest first: the running
// and held jobs of host, this host's nibfin-host, and the job records of
// the Worker n read. jobsErr says why records may be missing.
func IssueJobs(n *NibfinReport, host *op.NibfinHostReport, repo string, number int) (jobs []IssueJob, jobsErr *op.Error) {
	jobs = []IssueJob{}
	if host != nil {
		for _, j := range host.Jobs {
			if j.Issue == number && strings.EqualFold(j.Repo, repo) {
				jobs = append(jobs, IssueJob{Stage: j.Stage, State: j.State, Code: j.Code, StartedAt: j.StartedAt, ID: j.ID})
			}
		}
	}
	recs, err := n.records()
	for _, r := range recs {
		if r.Issue == number && strings.EqualFold(r.Repo, repo) {
			jobs = append(jobs, IssueJob{Stage: r.Stage, State: "done", Result: r.Result, Host: r.Host, StartedAt: r.StartedAt, EndedAt: r.EndedAt})
		}
	}
	sort.SliceStable(jobs, func(i, j int) bool { return newer(jobs[i].StartedAt, jobs[j].StartedAt) })
	return jobs, err
}

// newer orders RFC 3339 times, newest first; an unreadable time sorts last.
func newer(a, b string) bool {
	ta, ea := time.Parse(time.RFC3339, a)
	tb, eb := time.Parse(time.RFC3339, b)
	switch {
	case ea != nil || eb != nil:
		return ea == nil && eb != nil
	}
	return ta.After(tb)
}

// fillJobs sets every Issue's jobs on the Worker path.
func fillJobs(n *NibfinReport, host *op.HostReport, groups []*repoGroup) {
	var nh *op.NibfinHostReport
	if host != nil {
		nh = host.NibfinHost
	}
	for _, g := range groups {
		for _, is := range g.issues {
			is.Jobs, is.JobsError = IssueJobs(n, nh, g.repo, is.Number)
		}
	}
}

// lastJob is the newest record of repo, and why it is unknown.
func lastJob(n *NibfinReport, repo string) (*WorkerRecord, *op.Error) {
	recs, err := n.records()
	for _, r := range recs {
		if strings.EqualFold(r.Repo, repo) {
			r := r
			return &r, nil
		}
	}
	return nil, err
}

// registration finds repo among the Workers' registrations. ok is false
// when it is not found and some registrations could not be read.
func registration(n *NibfinReport, repo string) (reg *Registration, ok bool, err *op.Error) {
	if len(n.Workers) == 0 {
		return nil, false, op.AsError(op.Errorf(op.CodeWorkerMissing, "no Nibfin Worker was read; run gh nibfin setup"))
	}
	for _, w := range n.Workers {
		for _, r := range w.Repos {
			if strings.EqualFold(r.Repo, repo) {
				r := r
				return &r, true, nil
			}
		}
		if w.ReposError != nil && err == nil {
			err = w.ReposError
		}
	}
	return nil, err == nil, err
}

// registered are the repositories registered with the Workers n read,
// once each, without case.
func (n *NibfinReport) registered() ([]string, *op.Error) {
	seen := map[string]bool{}
	var out []string
	var err *op.Error
	for _, w := range n.Workers {
		if w.ReposError != nil && err == nil {
			err = w.ReposError
		}
		for _, r := range w.Repos {
			if k := strings.ToLower(r.Repo); !seen[k] {
				seen[k] = true
				out = append(out, r.Repo)
			}
		}
	}
	return out, err
}
