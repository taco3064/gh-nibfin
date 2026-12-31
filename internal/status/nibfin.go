package status

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	ws "github.com/taco3064/gh-nibfin/internal/setup"
)

// This file decides which Nibfin Worker data status reads and reads it
// (Proposal R5.43–R5.50, R5.90).
//
// With the gh user's nibfin-host here status reads each installation it serves
// with that connection's host key; without it, only the user's installations,
// registrations and each installation's queue count, with the Nibfin App user
// token. In both cases each pending
// Issue's exclusion state is read from GET /exclusion with the Nibfin App user
// token, the only credential that route accepts (R5.90, R5.104). The Worker is
// the shared one whose URL is built into gh nibfin; its build commit is
// public.

// SchemaVersion is the version of the status --json format. The format
// before it was versioned counts as 1.
const SchemaVersion = 3

// workerGitHub is the only GitHub host with the Nibfin Worker, whose
// registrations name repositories there.
const workerGitHub = ws.GitHubHost

// The path and sources of NibfinReport.
const (
	PathWorker = "worker"
	SourceHost = "host"
	SourceGist = "gist"
)

// NibfinReport is how status found the data it shows: the nibfin-host
// state of this host and the Worker it read.
type NibfinReport struct {
	// Path is always worker: the data comes from nibfin-host and the Nibfin
	// Worker.
	Path string `json:"path"`
	// Source is host (read with this host's nibfin-host) or gist (read
	// without a nibfin-host here; the value keeps its name for the format).
	Source string `json:"source,omitempty"`
	// Host is present, absent or unknown: whether this host was read and
	// has the gh user's nibfin-host. HostError says why it is unknown.
	Host      string    `json:"host"`
	HostError *op.Error `json:"hostError,omitempty"`
	// Note says, on the gist source or for a limited station, what is not
	// read and why.
	Note string `json:"note,omitempty"`
	// Error is a routing failure.
	Error *op.Error `json:"error,omitempty"`
	// Workers are the Workers read: one per App installation.
	Workers []WorkerReport `json:"workers,omitempty"`
	// Build is the nibfin-core commit the Worker was built from, "" when it
	// reports none; BuildError says why it is unknown.
	Build      string    `json:"build,omitempty"`
	BuildError *op.Error `json:"buildError,omitempty"`
	// Limited is true for a station limited to named repositories, which is
	// reported without any GitHub account; Note says what is not read.
	Limited bool `json:"limited,omitempty"`
}

// WorkerReport is one Nibfin Worker as status read it.
type WorkerReport struct {
	URL string `json:"url"`
	// Installation is the App installation this report is of.
	Installation int64 `json:"installation,omitempty"`
	// Owner is the account or organization of the installation; OwnerType is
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
	// Repos are the repositories the user registered in the installation.
	Repos      []Registration `json:"repos"`
	ReposError *op.Error      `json:"reposError,omitempty"`
}

// WorkerQueue is a Worker's queue and hosts.
type WorkerQueue struct {
	Queued      int `json:"queued"`
	Running     int `json:"running"`
	HostsOnline int `json:"hostsOnline"`
	HostsTotal  int `json:"hostsTotal"`
	// Verification are the verification slots, apart from the providers' slots;
	// absent when the Worker reports none.
	Verification *op.HostSlotCount `json:"verification,omitempty"`
	// Shared is the concurrent jobs of the stations online and how many are
	// busy; absent when the Worker reports none.
	Shared *op.HostSlotCount `json:"shared,omitempty"`
	// SharedStations are the online stations whose places another account
	// shares; absent when there is none or the Worker does not say.
	SharedStations []SharedStation `json:"sharedStations,omitempty"`
}

// SharedStation is a station whose places are shared with another account.
// Shared is this account's concurrent jobs on it and JobLimit the most
// concurrent jobs of the whole station, over all accounts; each is absent when
// the Worker does not say.
type SharedStation struct {
	Name     string            `json:"name"`
	Login    string            `json:"login,omitempty"`
	Shared   *op.HostSlotCount `json:"shared,omitempty"`
	JobLimit *int              `json:"jobLimit,omitempty"`
}

// WorkerHost is one host registered with the Worker.
type WorkerHost struct {
	Name   string `json:"name"`
	Login  string `json:"login,omitempty"`
	Online bool   `json:"online"`
	// Slots are its slots per provider while it is online.
	Slots map[string]int `json:"slots"`
	Busy  int            `json:"busy"`
	// Verification is how many verification slots it has, absent when the
	// Worker reports none.
	Verification *int `json:"verification,omitempty"`
	// Shared is its concurrent jobs and how many are busy, absent when the
	// Worker reports none.
	Shared *op.HostSlotCount `json:"shared,omitempty"`
	// JobLimit is the most concurrent jobs of the whole station, over all the
	// accounts it serves, and SharesPlaces whether another account shares its
	// places; each is absent when the Worker does not say, as for an offline
	// station.
	JobLimit     *int  `json:"jobLimit,omitempty"`
	SharesPlaces *bool `json:"sharesPlaces,omitempty"`
}

// WorkerRecord is one job the Worker finished in the last 24 hours
// (Proposal R4.58). A job is about Issue or, when Issue is 0, a commit; a
// verify job has neither and is about its repository only.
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
// Issue or, when Issue is 0, a commit; a verify job has neither and is about
// its repository only.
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
	// Station names the station that holds a queued job which has no free
	// place there yet; absent otherwise.
	Station string `json:"station,omitempty"`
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
	// Reason is why this host's nibfin-host holds the job, as
	// host.nibfinHost.jobs[] gives it; a Worker record has none.
	Reason string `json:"reason,omitempty"`
}

// Tests replace these.
var (
	readCaller   = func(ctx context.Context) (op.Caller, error) { return ws.HostSide{}.Caller(ctx) }
	probeHost    = func(ctx context.Context, user int64) nibfinProbe { return realProbe{op.ProbeNibfinHost(ctx, user)} }
	sharedWorker = func() nibfinWorker { return realWorker{} }
)

// nibfinProbe is this host's nibfin-host read (op.NibfinHostProbe).
type nibfinProbe interface {
	State() (string, *op.Error)
	Report(ctx context.Context) op.HostReport
	Keys(ctx context.Context) ([]op.ConnectionKey, error)
}

type realProbe struct{ p *op.NibfinHostProbe }

func (r realProbe) State() (string, *op.Error)               { return r.p.State, r.p.Error }
func (r realProbe) Report(ctx context.Context) op.HostReport { return r.p.Report(ctx) }
func (r realProbe) Keys(ctx context.Context) ([]op.ConnectionKey, error) {
	return r.p.Keys(ctx)
}

// nibfinWorker is the shared Worker as status reads it.
type nibfinWorker interface {
	URL() string
	HostStatus(ctx context.Context, installation int64, key string) (nibfinapp.WorkerStatus, error)
	// Installations are the user's, read with the stored App user token;
	// status asks nobody to authorize.
	Installations(ctx context.Context) ([]nibfinapp.UserInstallation, error)
	// UserStatus is GET /status of the installation, read with the stored App
	// user token; status asks nobody to authorize.
	UserStatus(ctx context.Context, installation int64) (nibfinapp.WorkerStatus, error)
	Build(ctx context.Context) (string, error)
	// Exclusion is the exclusion state of the Issue of repo (OWNER/REPO),
	// read with the stored App user token.
	Exclusion(ctx context.Context, repo string, issue int) (op.Exclusion, error)
}

type realWorker struct{}

func (realWorker) Exclusion(ctx context.Context, repo string, issue int) (op.Exclusion, error) {
	return ws.HostSide{}.ReadExclusion(ctx, op.AuthIO{}, repo, issue)
}

func (realWorker) URL() string { return nibfinapp.Current().WorkerURL }

func (realWorker) HostStatus(ctx context.Context, installation int64, key string) (nibfinapp.WorkerStatus, error) {
	return nibfinapp.HostStatus(ctx, installation, key)
}

func (realWorker) Installations(ctx context.Context) (out []nibfinapp.UserInstallation, err error) {
	gh, err := ws.GitHub()
	if err != nil {
		return nil, err
	}
	_, err = appauth.With(ctx, gh, appauth.IO{}, func(token string) (err error) {
		out, _, err = nibfinapp.Installations(ctx, token)
		return err
	})
	return out, err
}

func (realWorker) UserStatus(ctx context.Context, installation int64) (out nibfinapp.WorkerStatus, err error) {
	gh, err := ws.GitHub()
	if err != nil {
		return out, err
	}
	_, err = appauth.With(ctx, gh, appauth.IO{}, func(token string) (err error) {
		out, err = nibfinapp.UserStatus(ctx, installation, token)
		return err
	})
	return out, err
}

func (realWorker) Build(ctx context.Context) (string, error) { return nibfinapp.Build(ctx) }

// routing is the outcome of route: the report, the gh user and what the
// Workers are read from.
type routing struct {
	report NibfinReport
	caller op.Caller
	// callerOK is whether caller was read.
	callerOK bool
	probe    nibfinProbe
	// installation is that of a limited station's connection.
	installation int64
}

// route looks for a station limited to named repositories, which is read
// without a gh user, and otherwise routes by the gh user.
func route(ctx context.Context) *routing {
	if lim := findLimited(ctx); lim.Found {
		return limitedRoute(ctx, lim)
	}
	return userRoute(ctx)
}

// userRoute reads the gh user and this host's nibfin-host, and decides the
// source: the user's nibfin-host here (source host), else the Worker without
// a host key (source gist).
func userRoute(ctx context.Context) *routing {
	rt := &routing{report: NibfinReport{Path: PathWorker, Source: SourceGist, Host: op.HostUnknown}}
	c, err := readCaller(ctx)
	if err != nil {
		e := op.AsError(err)
		rt.report.Error = e
		rt.report.HostError = op.AsError(op.Errorf(e.Code, "the gh user could not be read, so their nibfin-host on this host is unknown: %v", e))
		rt.probe = realProbe{op.UnreadNibfinHost(rt.report.HostError)}
		rt.report.Note = gistNote(rt.report.Host, rt.report.HostError)
		return rt
	}
	rt.caller, rt.callerOK = c, true
	rt.probe = probeHost(ctx, c.ID)
	state, herr := rt.probe.State()
	rt.report.Host, rt.report.HostError = state, herr
	if state == op.HostPresent {
		rt.report.Source = SourceHost
		return rt
	}
	rt.report.Note = gistNote(state, herr)
	return rt
}

// gistNote says why the gist source reads no job records: this host has no
// nibfin-host for the gh user, or it could not be read.
func gistNote(state string, herr *op.Error) string {
	if state == op.HostAbsent {
		return "this machine has no station yet; run gh nibfin station add to see the job records, the queued and running jobs and the Worker's diagnostics"
	}
	return "this machine's nibfin-host could not be read: " + herr.Error() + "; the Nibfin job records and queue details need it"
}

// noRecords is why the gist source has no job records.
func (rt *routing) noRecords() *op.Error {
	if rt.report.Host == op.HostAbsent {
		return op.AsError(op.Errorf(op.CodeHostMissing, "this machine has no station yet; run gh nibfin station add"))
	}
	code := op.CodeHostMissing
	if rt.report.HostError != nil {
		code = rt.report.HostError.Code
	}
	return op.AsError(op.Errorf(code, "%s", rt.report.Note))
}

// readWorkers reads the Worker into the report: on the host source each
// installation the station serves with its host key, on the gist source the
// user's installations and registrations without one.
func (rt *routing) readWorkers(ctx context.Context) {
	w := sharedWorker()
	rt.report.Workers = []WorkerReport{}
	build, err := w.Build(ctx)
	rt.report.Build, rt.report.BuildError = build, op.AsError(err)
	if rt.report.Limited {
		rt.limitedWorker(w)
		return
	}
	var installations []nibfinapp.UserInstallation
	var listErr error
	if rt.callerOK {
		installations, listErr = w.Installations(ctx)
	} else {
		listErr = rt.report.HostError
	}
	if rt.report.Source == SourceHost {
		rt.hostWorkers(ctx, w, installations, listErr)
		return
	}
	missing := rt.noRecords()
	for _, in := range installations {
		wr := WorkerReport{URL: w.URL(), Installation: in.ID, Owner: in.Login, OwnerType: in.Type, StatusError: missing}
		// The queue count needs no host key: the user token reads it (R5.90).
		if st, err := w.UserStatus(ctx, in.ID); err != nil {
			wr.QueueError = op.AsError(err)
		} else {
			wr.Queue = queueOf(st)
		}
		wr.Repos = rt.registrations(w, in)
		rt.report.Workers = append(rt.report.Workers, wr)
	}
	if len(rt.report.Workers) == 0 {
		queueErr := op.AsError(listErr)
		if listErr == nil {
			queueErr = op.AsError(op.Errorf(op.CodeAppNotInstalled, "no installation of yours has a queue to read"))
		}
		rt.report.Workers = append(rt.report.Workers, WorkerReport{URL: w.URL(), QueueError: queueErr, StatusError: missing,
			Repos: []Registration{}, ReposError: op.AsError(listErr)})
	}
}

// registrations are the user's registrations in the installation.
func (rt *routing) registrations(w nibfinWorker, in nibfinapp.UserInstallation) []Registration {
	out := []Registration{}
	for _, repo := range in.Repos {
		out = append(out, Registration{Repo: repo, By: rt.caller.Login, Worker: w.URL()})
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Repo) < strings.ToLower(out[j].Repo) })
	return out
}

// hostWorkers reads one report per own connection of this host's station,
// the default one first.
func (rt *routing) hostWorkers(ctx context.Context, w nibfinWorker, installations []nibfinapp.UserInstallation, listErr error) {
	keys, err := rt.probe.Keys(ctx)
	if err != nil {
		e := op.AsError(err)
		rt.report.Workers = append(rt.report.Workers, WorkerReport{URL: w.URL(), QueueError: e, StatusError: e, Repos: []Registration{}, ReposError: e})
		return
	}
	for _, k := range keys {
		wr := WorkerReport{URL: w.URL(), Installation: k.Installation, Repos: []Registration{}, ReposError: op.AsError(listErr)}
		for _, in := range installations {
			if in.ID == k.Installation {
				wr.Owner, wr.OwnerType, wr.Repos = in.Login, in.Type, rt.registrations(w, in)
			}
		}
		rt.report.Workers = append(rt.report.Workers, readStatus(ctx, w, wr, k.Key))
	}
}

// queueOf is the queue count and station count of a Worker's answer.
func queueOf(st nibfinapp.WorkerStatus) *WorkerQueue {
	q := &WorkerQueue{Queued: st.Queued, Running: st.Running, HostsTotal: len(st.Hosts), Verification: st.Verification, Shared: st.Shared}
	for _, h := range st.Hosts {
		if h.Online {
			q.HostsOnline++
			if h.SharesPlaces != nil && *h.SharesPlaces {
				q.SharedStations = append(q.SharedStations, SharedStation{Name: h.Name, Login: h.Login, Shared: h.Shared, JobLimit: h.JobLimit})
			}
		}
	}
	return q
}

// readStatus adds what GET /status says with the host key to wr.
func readStatus(ctx context.Context, w nibfinWorker, wr WorkerReport, key string) WorkerReport {
	st, err := w.HostStatus(ctx, wr.Installation, key)
	if err != nil {
		e := op.AsError(err)
		wr.QueueError, wr.StatusError = e, e
		return wr
	}
	for _, h := range st.Hosts {
		wr.Hosts = append(wr.Hosts, WorkerHost{Name: h.Name, Login: h.Login, Online: h.Online, Slots: h.Slots, Busy: h.Busy, Verification: h.Verification, Shared: h.Shared, JobLimit: h.JobLimit, SharesPlaces: h.SharesPlaces})
	}
	wr.Queue = queueOf(st)
	for _, r := range st.Records {
		wr.Records = append(wr.Records, WorkerRecord(r))
	}
	sort.SliceStable(wr.Records, func(i, j int) bool { return wr.Records[i].EndedAt > wr.Records[j].EndedAt })
	wr.Jobs = converted(st.Jobs, func(j nibfinapp.WorkerJob) WorkerJob { return WorkerJob(j) })
	wr.Diagnostics = converted(st.Diagnostics, func(d nibfinapp.WorkerDiagnostic) WorkerDiagnostic { return WorkerDiagnostic(d) })
	// Not StatusError, which would also mark the job records as incomplete.
	if st.InvalidItems > 0 {
		wr.JobsError = op.AsError(op.Errorf(op.CodeWorkerError, "Nibfin Worker %s of installation %d listed %d job(s) or diagnostic(s) with fields that are not valid; they are left out", wr.URL, wr.Installation, st.InvalidItems))
	}
	if st.Invalid > 0 {
		wr.StatusError = op.AsError(op.Errorf(op.CodeWorkerError, "Nibfin Worker %s of installation %d listed %d station(s) or record(s) with fields that are not valid; they are left out", wr.URL, wr.Installation, st.Invalid))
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

// ReadNibfin reads the routing and the Workers without the rest of status,
// for the Dashboard's live updates.
func ReadNibfin(ctx context.Context) NibfinReport {
	rt := route(ctx)
	rt.readWorkers(ctx)
	return rt.report
}

// records are the job records of the host source's installations, newest
// first, and why some are missing.
func (n *NibfinReport) records() ([]WorkerRecord, *op.Error) {
	if len(n.Workers) == 0 {
		return nil, op.AsError(op.Errorf(op.CodeWorkerMissing, "no Nibfin Worker was read"))
	}
	if n.Source != SourceHost {
		return nil, n.Workers[0].StatusError
	}
	var out []WorkerRecord
	var err *op.Error
	for _, w := range n.Workers {
		out = append(out, w.Records...)
		if err == nil {
			err = w.StatusError
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].EndedAt > out[j].EndedAt })
	return out, err
}

// IssueJobs are the Nibfin jobs of repo#number, newest first: the running
// and held jobs of host, this host's nibfin-host, and the job records of
// the Worker n read. jobsErr says why records may be missing.
func IssueJobs(n *NibfinReport, host *op.NibfinHostReport, repo string, number int) (jobs []IssueJob, jobsErr *op.Error) {
	jobs = []IssueJob{}
	if host != nil {
		for _, j := range host.Jobs {
			if j.Issue == number && strings.EqualFold(j.Repo, repo) {
				jobs = append(jobs, IssueJob{Stage: j.Stage, State: j.State, Code: j.Code, StartedAt: j.StartedAt, ID: j.ID, Reason: j.Reason})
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

// fillJobs sets every Issue's jobs.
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
