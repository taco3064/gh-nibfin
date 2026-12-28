package status

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

const (
	hostWorkerURL = "https://nibfin-42.octo.workers.dev"
	gistWorkerURL = "https://nibfin-9.octo.workers.dev"
	jobRunning    = "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11"
	buildCommit   = "2222222222222222222222222222222222222222"
)

// fakeProbe is this host's nibfin-host read.
type fakeProbe struct {
	state    string
	err      *op.Error
	report   op.HostReport
	keys     []op.ConnectionKey
	keyErr   error
	keyReads int
}

func (p *fakeProbe) State() (string, *op.Error)           { return p.state, p.err }
func (p *fakeProbe) Report(context.Context) op.HostReport { return p.report }
func (p *fakeProbe) Keys(context.Context) ([]op.ConnectionKey, error) {
	p.keyReads++
	return p.keys, p.keyErr
}

// ownKey is the key of the default connection, to installation 10.
func ownKey(key string) []op.ConnectionKey {
	return []op.ConnectionKey{{Installation: 10, Kind: "own", Key: key}}
}

// fakeWorker is the Nibfin Worker; keys are the host keys it was sent.
type fakeWorker struct {
	url           string
	status        nibfinapp.WorkerStatus
	statusErr     error
	installations []nibfinapp.UserInstallation
	listErr       error
	buildErr      error
	keys          []string
	// userStatus is the answer to UserStatus; userReads the installations asked.
	userStatus    nibfinapp.WorkerStatus
	userStatusErr error
	userReads     []int64
	// exclusions are the exclusion states by OWNER/REPO#N; an Issue without
	// one has no pending label. exclusionReads are those asked for.
	exclusions     map[string]op.Exclusion
	exclusionErr   error
	exclusionReads []string
}

func (w *fakeWorker) Exclusion(_ context.Context, repo string, issue int) (op.Exclusion, error) {
	key := fmt.Sprintf("%s#%d", repo, issue)
	w.exclusionReads = append(w.exclusionReads, key)
	return w.exclusions[key], w.exclusionErr
}

func (w *fakeWorker) URL() string { return w.url }
func (w *fakeWorker) HostStatus(_ context.Context, _ int64, key string) (nibfinapp.WorkerStatus, error) {
	w.keys = append(w.keys, key)
	return w.status, w.statusErr
}
func (w *fakeWorker) Installations(context.Context) ([]nibfinapp.UserInstallation, error) {
	return w.installations, w.listErr
}
func (w *fakeWorker) Build(context.Context) (string, error) {
	if w.buildErr != nil {
		return "", w.buildErr
	}
	return buildCommit, nil
}

// routeFixture is what routing reads. The one Worker is gist's first, else
// the one of at, else a Worker with nothing to report.
type routeFixture struct {
	caller    op.Caller
	callerErr error
	probe     *fakeProbe
	gist      []nibfinWorker
	at        map[string]*fakeWorker
}

func useRoute(t *testing.T, f *routeFixture) *routeFixture {
	t.Helper()
	oldC, oldP, oldW := readCaller, probeHost, sharedWorker
	oldL := findLimited
	findLimited = func(context.Context) op.LimitedStation { return op.LimitedStation{} }
	t.Cleanup(func() { findLimited = oldL })
	t.Cleanup(func() { readCaller, probeHost, sharedWorker = oldC, oldP, oldW })
	readCaller = func(context.Context) (op.Caller, error) { return f.caller, f.callerErr }
	probeHost = func(_ context.Context, user int64) nibfinProbe {
		if user != f.caller.ID {
			t.Errorf("probe for user %d", user)
		}
		return f.probe
	}
	sharedWorker = func() nibfinWorker {
		if len(f.gist) > 0 {
			return f.gist[0]
		}
		for _, w := range f.at {
			return w
		}
		return &fakeWorker{url: hostWorkerURL}
	}
	return f
}

func boolp(b bool) *bool { return &b }

// presentHost is a host report with 2 claude slots and one busy job.
func presentHost() op.HostReport {
	return op.HostReport{
		Host:      op.HostInfo{Describe: "fake", Running: true},
		Providers: []op.ProviderReport{{Provider: "claude", LoggedIn: true}},
		NibfinHost: &op.NibfinHostReport{Installed: boolp(true), Service: "active", Image: imgA, Worker: hostWorkerURL, Name: "box",
			Link:         &op.HostLink{State: "connected", Since: "2026-12-01T10:00:00Z"},
			Slots:        []op.HostSlot{{Provider: "claude", Total: 2, Busy: 1}},
			Verification: &op.HostSlotCount{Total: 1, Busy: 1},
			Jobs:         []op.HostJobReport{{ID: jobRunning, Repo: "O/R", Issue: 7, Stage: "deliver", Provider: "claude", State: "running", StartedAt: "2026-12-01T10:05:00Z"}}},
	}
}

func hostWorker() *fakeWorker {
	return &fakeWorker{url: hostWorkerURL,
		status: nibfinapp.WorkerStatus{Queued: 3, Running: 1,
			Verification: &op.HostSlotCount{Total: 2, Busy: 1},
			Hosts:        []nibfinapp.WorkerHost{{Name: "box", Login: "octo", Online: true, Slots: map[string]int{"claude": 2}, Busy: 1, Verification: new(int)}, {Name: "old", Login: "octo"}},
			Records: []nibfinapp.JobRecord{
				{Repo: "o/r", Issue: 7, Stage: "shape", Host: "box", StartedAt: "2026-12-01T09:00:00Z", EndedAt: "2026-12-01T09:10:00Z", Result: "success"},
				{Repo: "o/r", Issue: 8, Stage: "scope", Host: "box", StartedAt: "2026-12-01T09:20:00Z", EndedAt: "2026-12-01T09:30:00Z", Result: "JOB_FAILED"},
				{Repo: "o/other", Issue: 7, Stage: "shape", Host: "box", StartedAt: "2026-12-01T08:00:00Z", EndedAt: "2026-12-01T08:10:00Z", Result: "success"},
			}},
		installations: []nibfinapp.UserInstallation{{ID: 10, Login: "octo", Type: "User", Repos: []string{"o/r", "o/gone"}}}}
}

// workerRoutes are the GitHub answers of both views of o/r.
func workerRoutes() map[string]any {
	return map[string]any{
		searchPath(1): map[string]any{"total_count": 1, "items": []any{item("o/r", 7, "scope")}},
		"repos/o/r/issues?state=open&per_page=100&page=1": []any{item("o/r", 7, "scope"), item("o/r", 9)},
		"repos/o/r": map[string]any{"full_name": "o/r", "html_url": "https://github.com/o/r", "visibility": "private",
			"permissions": map[string]bool{"admin": false, "push": true, "pull": true}},
	}
}

func decodeRes(t *testing.T, res op.Result) map[string]any {
	t.Helper()
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestWorkerPathHostSource(t *testing.T) {
	fx := setup(t, workerRoutes())
	w := hostWorker()
	probe := &fakeProbe{state: op.HostPresent, report: presentHost(), keys: ownKey("hk-secret")}
	useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: probe, at: map[string]*fakeWorker{hostWorkerURL: w}})

	res := run(t, "")
	if len(w.userReads) != 0 {
		t.Errorf("user token read on the host source: %v", w.userReads)
	}
	if len(w.keys) != 1 || w.keys[0] != "hk-secret" {
		t.Errorf("keys %q", w.keys)
	}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), "hk-secret") {
		t.Errorf("host key in output: %s", b)
	}
	noEarlierReads(t, fx)
	if slices.Contains(fx.gh.gets, "user") {
		t.Errorf("read the user routing read: %v", fx.gh.gets)
	}
	m := decodeRes(t, res)
	if m["schemaVersion"] != float64(3) {
		t.Errorf("schemaVersion = %v", m["schemaVersion"])
	}
	n := m["nibfin"].(map[string]any)
	if n["path"] != "worker" || n["source"] != "host" || n["host"] != "present" || n["note"] != nil {
		t.Errorf("nibfin = %v", n)
	}
	wr := n["workers"].([]any)[0].(map[string]any)
	q := wr["queue"].(map[string]any)
	if q["queued"] != float64(3) || q["hostsOnline"] != float64(1) || q["hostsTotal"] != float64(2) || wr["owner"] != "octo" || wr["installation"] != float64(10) || n["build"] != buildCommit || len(wr["records"].([]any)) != 3 {
		t.Errorf("worker = %v", wr)
	}
	// Verification slots travel beside the Runner slots, never among them.
	qv := q["verification"].(map[string]any)
	hv := m["host"].(map[string]any)["nibfinHost"].(map[string]any)["verification"].(map[string]any)
	if qv["total"] != float64(2) || qv["busy"] != float64(1) || hv["total"] != float64(1) || wr["hosts"].([]any)[0].(map[string]any)["verification"] != float64(0) {
		t.Errorf("verification = %v %v", wr, hv)
	}
	// Expected outcome 1: both slots, the busy Issue and its stage.
	nh := m["host"].(map[string]any)["nibfinHost"].(map[string]any)
	slot := nh["slots"].([]any)[0].(map[string]any)
	job := nh["jobs"].([]any)[0].(map[string]any)
	if slot["total"] != float64(2) || slot["busy"] != float64(1) || job["issue"] != float64(7) || job["stage"] != "deliver" {
		t.Errorf("nibfinHost = %v", nh)
	}
	if m["user"] != "me" {
		t.Errorf("user = %v", m["user"])
	}
	repo := m["repos"].([]any)[0].(map[string]any)
	is := repo["issues"].([]any)[0].(map[string]any)
	jobs := is["jobs"].([]any)
	if len(jobs) != 2 || jobs[0].(map[string]any)["id"] != jobRunning || jobs[0].(map[string]any)["state"] != "running" ||
		jobs[1].(map[string]any)["state"] != "done" || jobs[1].(map[string]any)["result"] != "success" || is["jobsError"] != nil || len(is["runs"].([]any)) != 0 {
		t.Errorf("issue = %v", is)
	}
	nr := m["nibfinRepos"].([]any)
	if len(nr) != 1 || nr[0].(map[string]any)["permission"] != "WRITE" || nr[0].(map[string]any)["visibility"] != "PRIVATE" {
		t.Errorf("nibfinRepos = %v (%v)", nr, m["nibfinReposError"])
	}
	if err := validate(compileSchema(t), outputOf(t, res)); err != nil {
		t.Errorf("schema: %v", err)
	}
}

func TestWorkerPathRepoView(t *testing.T) {
	setup(t, workerRoutes())
	w := hostWorker()
	probe := &fakeProbe{state: op.HostPresent, report: presentHost(), keys: ownKey("hk")}
	useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: probe, at: map[string]*fakeWorker{hostWorkerURL: w}})

	res := run(t, "github.com/o/r")
	m := decodeRes(t, res)
	if m["registered"] != true || m["registration"].(map[string]any)["by"] != "me" {
		t.Errorf("registered = %v %v", m["registered"], m["registration"])
	}
	last := m["lastJob"].(map[string]any)
	if last["stage"] != "scope" || last["result"] != "JOB_FAILED" || m["lastJobError"] != nil {
		t.Errorf("lastJob = %v", last)
	}
	issues := m["issues"].([]any)
	if len(issues) != 2 || len(issues[1].(map[string]any)["jobs"].([]any)) != 0 {
		t.Errorf("issues = %v", issues)
	}
	if err := validate(compileSchema(t), outputOf(t, res)); err != nil {
		t.Errorf("schema: %v", err)
	}
}

func TestWorkerPathGistSource(t *testing.T) {
	for _, tc := range []struct {
		name  string
		probe *fakeProbe
		note  string
		code  string
	}{
		{"absent with setup", &fakeProbe{state: op.HostAbsent}, "run gh nibfin station add", op.CodeHostMissing},
		{"absent with a record", &fakeProbe{state: op.HostAbsent}, "run gh nibfin station add", op.CodeHostMissing},
		{"stopped machine", &fakeProbe{state: op.HostUnknown, err: op.AsError(op.Errorf(op.CodeMachineStopped, "fake is stopped; start it (podman machine start)"))}, "could not be read", op.CodeMachineStopped},
		{"podman missing", &fakeProbe{state: op.HostUnknown, err: op.AsError(op.Errorf(op.CodePodmanMissing, "no podman"))}, "could not be read", op.CodePodmanMissing},
		{"read failure", &fakeProbe{state: op.HostUnknown, err: op.AsError(op.Errorf(op.CodePodmanFailed, "permission denied"))}, "could not be read", op.CodePodmanFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup(t, workerRoutes())
			gw := &fakeWorker{url: gistWorkerURL, installations: []nibfinapp.UserInstallation{{ID: 10, Login: "acme", Type: "Organization", Repos: []string{"O/R"}}},
				userStatus: nibfinapp.WorkerStatus{Queued: 2, Running: 1, Hosts: []nibfinapp.WorkerHost{{Name: "box", Online: true}, {Name: "old"}}}}
			tc.probe.report = op.HostReport{NibfinHost: &op.NibfinHostReport{Slots: []op.HostSlot{}, Jobs: []op.HostJobReport{}, Error: tc.probe.err}}
			useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: tc.probe, gist: []nibfinWorker{gw}})

			for _, view := range []string{"", "github.com/o/r"} {
				res := run(t, view)
				m := decodeRes(t, res)
				n := m["nibfin"].(map[string]any)
				if n["path"] != "worker" || n["source"] != "gist" || n["host"] != tc.probe.state || !strings.Contains(n["note"].(string), tc.note) {
					t.Errorf("nibfin = %v", n)
				}
				if tc.probe.state == op.HostUnknown && (n["hostError"].(map[string]any)["code"] != tc.code || strings.Contains(n["note"].(string), "station add")) {
					t.Errorf("unknown host = %v", n)
				}
				wr := n["workers"].([]any)[0].(map[string]any)
				q, _ := wr["queue"].(map[string]any)
				if q == nil || q["queued"] != float64(2) || q["hostsOnline"] != float64(1) || wr["queueError"] != nil || wr["hosts"] != nil || wr["records"] != nil || len(wr["repos"].([]any)) != 1 || wr["statusError"].(map[string]any)["code"] != tc.code {
					t.Errorf("worker = %v", wr)
				}
				if tc.probe.keyReads != 0 || len(gw.keys) != 0 {
					t.Errorf("host key read %d, sent %q", tc.probe.keyReads, gw.keys)
				}
				if view != "" {
					if m["registered"] != true || m["lastJobError"].(map[string]any)["code"] != tc.code {
						t.Errorf("repo view = %v %v", m["registered"], m["lastJobError"])
					}
				} else {
					is := m["repos"].([]any)[0].(map[string]any)["issues"].([]any)[0].(map[string]any)
					if is["jobsError"].(map[string]any)["code"] != tc.code {
						t.Errorf("issue = %v", is)
					}
				}
				if err := validate(compileSchema(t), outputOf(t, res)); err != nil {
					t.Errorf("schema: %v", err)
				}
			}
		})
	}
}

// The host source lists the Worker's jobs and diagnostics. An empty list is
// kept apart from the list an earlier Worker does not send, and invalid
// items leave the records and Issue jobs as they are.
func TestWorkerPathJobs(t *testing.T) {
	jobs := []nibfinapp.WorkerJob{
		{Repo: "o/r", Issue: 7, Stage: "deliver", State: "running", Host: "old", Online: boolp(false), Waiting: "HOST_OFFLINE"},
		{Repo: "o/r", SHA: "0123456789abcdef0123456789abcdef01234567", Stage: "route", State: "queued", Waiting: "NO_HOST"},
	}
	diags := []nibfinapp.WorkerDiagnostic{{Repo: "o/r", Code: "OFFLINE_REQUEUE_INVALID", Message: "The default of 60 minutes applies."}}
	for _, tc := range []struct {
		name    string
		jobs    []nibfinapp.WorkerJob
		diags   []nibfinapp.WorkerDiagnostic
		invalid int
		want    []string
		lacks   []string
	}{
		{"listed", jobs, diags, 0, []string{
			`"jobs":[{"repo":"o/r","issue":7,"stage":"deliver","state":"running","host":"old","online":false,"waiting":"HOST_OFFLINE"},{"repo":"o/r","sha":"0123456789abcdef0123456789abcdef01234567","stage":"route","state":"queued","waiting":"NO_HOST"}]`,
			`"diagnostics":[{"repo":"o/r","code":"OFFLINE_REQUEUE_INVALID","message":"The default of 60 minutes applies."}]`}, []string{`"jobsError":{"code":"worker_error"`}},
		{"empty", []nibfinapp.WorkerJob{}, []nibfinapp.WorkerDiagnostic{}, 0, []string{`"jobs":[],"diagnostics":[],"repos"`}, nil},
		{"earlier Worker", nil, nil, 0, nil, []string{`"diagnostics"`, `"jobs":[],"diagnostics"`, `"statusError"`}},
		{"invalid items", []nibfinapp.WorkerJob{}, nil, 2, []string{`"jobsError":{"code":"worker_error"`, "listed 2 job(s) or diagnostic(s)"}, []string{`"statusError"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup(t, workerRoutes())
			w := hostWorker()
			w.status.Jobs, w.status.Diagnostics, w.status.InvalidItems = tc.jobs, tc.diags, tc.invalid
			probe := &fakeProbe{state: op.HostPresent, report: presentHost(), keys: ownKey("hk")}
			useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: probe, at: map[string]*fakeWorker{hostWorkerURL: w}})
			res := run(t, "")
			n := res["nibfin"].(NibfinReport)
			b, err := json.Marshal(n.Workers[0])
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range tc.want {
				if !strings.Contains(string(b), s) {
					t.Errorf("worker lacks %s: %s", s, b)
				}
			}
			for _, s := range tc.lacks {
				if strings.Contains(string(b), s) {
					t.Errorf("worker holds %s: %s", s, b)
				}
			}
			if tc.jobs == nil && (n.Workers[0].Jobs != nil || n.Workers[0].JobsError != nil) {
				t.Errorf("earlier Worker = %s", b)
			}
			is := res["repos"].([]RepoIssues)[0].Issues[0]
			if len(n.Workers[0].Records) != 3 || is.JobsError != nil || len(is.Jobs) != 2 {
				t.Errorf("records %d, Issue = %+v", len(n.Workers[0].Records), is)
			}
			if err := validate(compileSchema(t), outputOf(t, res)); err != nil {
				t.Errorf("schema: %v", err)
			}
		})
	}
}

// Without nibfin-host status reads the user's installations and
// registrations; the gh user it cannot read leaves the host unknown.
func TestRouteWithoutHost(t *testing.T) {
	down := op.Errorf(op.CodeWorkerError, "down")
	gw := &fakeWorker{url: gistWorkerURL, listErr: down, buildErr: down}
	useRoute(t, &routeFixture{caller: op.Caller{ID: 42}, probe: &fakeProbe{state: op.HostAbsent}, gist: []nibfinWorker{gw}})
	n := ReadNibfin(context.Background())
	if n.Path != PathWorker || n.Source != SourceGist || n.Error != nil || n.Note == "" || ecode(n.BuildError) != op.CodeWorkerError {
		t.Fatalf("report = %+v %v", n, n.Error)
	}
	if w := n.Workers[0]; ecode(w.QueueError) != op.CodeWorkerError || ecode(w.ReposError) != op.CodeWorkerError || w.Queue != nil || len(w.Repos) != 0 {
		t.Errorf("worker = %+v", w)
	}
	if reg, ok, err := registration(&n, "o/r"); reg != nil || ok || ecode(err) != op.CodeWorkerError {
		t.Errorf("registration = %v %v %v", reg, ok, err)
	}
	useRoute(t, &routeFixture{callerErr: op.Errorf(op.CodeGitHubAPIFailed, "boom")})
	n = ReadNibfin(context.Background())
	if n.Host != op.HostUnknown || n.HostError == nil || ecode(n.Error) != op.CodeGitHubAPIFailed {
		t.Errorf("caller failure = %+v %v", n, n.Error)
	}
	if _, _, err := registration(&NibfinReport{}, "o/r"); ecode(err) != op.CodeWorkerMissing {
		t.Errorf("registration without a Worker = %v", err)
	}
}

// A station serving two installations has one report for each, the default
// one first, and the job records of both.
func TestWorkerPathTwoInstallations(t *testing.T) {
	w := hostWorker()
	w.installations = append(w.installations, nibfinapp.UserInstallation{ID: 20, Login: "acme", Type: "Organization", Repos: []string{"acme/b", "acme/A"}})
	keys := append(ownKey("hk"), op.ConnectionKey{Installation: 20, Kind: "own", Key: "hk-20"})
	useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: &fakeProbe{state: op.HostPresent, keys: keys}, at: map[string]*fakeWorker{hostWorkerURL: w}})
	n := ReadNibfin(context.Background())
	if len(n.Workers) != 2 || n.Workers[0].Installation != 10 || n.Workers[1].Installation != 20 || n.Workers[1].Owner != "acme" ||
		len(n.Workers[1].Repos) != 2 || n.Workers[1].Repos[0].Repo != "acme/A" || !slices.Equal(w.keys, []string{"hk", "hk-20"}) {
		t.Fatalf("workers = %+v, keys %v", n.Workers, w.keys)
	}
	if recs, err := n.records(); err != nil || len(recs) != 6 || recs[0].Stage != "scope" {
		t.Errorf("records = %v %v", recs, err)
	}
	if repos, err := n.registered(); err != nil || len(repos) != 4 {
		t.Errorf("registered = %v %v", repos, err)
	}
}

// The shared Worker is read at its built-in URL: its build without a
// credential, a station's status with the host key, and nothing of the user's
// without a stored token.
func TestSharedWorkerReads(t *testing.T) {
	var sent []string
	oldT, oldDir := nibfinapp.HTTPClient.Transport, appauth.ConfigDir
	t.Cleanup(func() { nibfinapp.HTTPClient.Transport, appauth.ConfigDir = oldT, oldDir })
	dir := t.TempDir()
	appauth.ConfigDir = func() (string, error) { return dir, nil }
	nibfinapp.HTTPClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.URL.Path+" "+r.Header.Get("Authorization"))
		body := `{"build":"` + buildCommit + `"}`
		if strings.HasSuffix(r.URL.Path, "/status") {
			body = `{"hosts":[],"queued":3,"running":0,"records":[]}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if (realWorker{}).URL() != nibfinapp.Current().WorkerURL {
		t.Error("URL")
	}
	if build, err := (realWorker{}).Build(context.Background()); build != buildCommit || err != nil {
		t.Errorf("build %q %v", build, err)
	}
	if st, err := (realWorker{}).HostStatus(context.Background(), 10, "hk-secret"); err != nil || st.Queued != 3 {
		t.Errorf("status %+v %v", st, err)
	}
	if want := []string{"/live ", "/installations/10/status Bearer hk-secret"}; !slices.Equal(sent, want) {
		t.Errorf("sent %q", sent)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHostWorkerFailures(t *testing.T) {
	present := func() *fakeProbe { return &fakeProbe{state: op.HostPresent, keys: ownKey("hk")} }
	// The key cannot be read: no GET /status.
	p := present()
	p.keyErr = op.Errorf(op.CodePodmanFailed, "cat failed")
	w := hostWorker()
	useRoute(t, &routeFixture{caller: op.Caller{ID: 42}, probe: p, at: map[string]*fakeWorker{hostWorkerURL: w}})
	if wr := ReadNibfin(context.Background()).Workers[0]; ecode(wr.StatusError) != op.CodePodmanFailed || len(w.keys) != 0 || len(wr.Repos) != 0 {
		t.Errorf("key = %+v", wr)
	}
	// The Worker refuses the key; invalid records are reported.
	w = hostWorker()
	w.statusErr = op.Errorf(op.CodeWorkerError, "HOST_KEY_INVALID: refused")
	useRoute(t, &routeFixture{caller: op.Caller{ID: 42}, probe: present(), at: map[string]*fakeWorker{hostWorkerURL: w}})
	if wr := ReadNibfin(context.Background()).Workers[0]; !strings.Contains(wr.StatusError.Error(), "HOST_KEY_INVALID") || wr.Queue != nil {
		t.Errorf("refused = %+v", wr)
	}
	w = hostWorker()
	w.status.Invalid = 2
	useRoute(t, &routeFixture{caller: op.Caller{ID: 42}, probe: present(), at: map[string]*fakeWorker{hostWorkerURL: w}})
	n := ReadNibfin(context.Background())
	if wr := n.Workers[0]; ecode(wr.StatusError) != op.CodeWorkerError || len(wr.Records) != 3 || wr.Records[0].Stage != "scope" {
		t.Errorf("invalid = %+v", wr)
	}
	// Records come with the status error: jobs are still listed.
	jobs, err := IssueJobs(&n, nil, "O/R", 7)
	if len(jobs) != 1 || ecode(err) != op.CodeWorkerError {
		t.Errorf("jobs = %+v %v", jobs, err)
	}
}

func TestRegisteredReposFailures(t *testing.T) {
	fx := setup(t, map[string]any{
		"repos/o/a": &api.HTTPError{StatusCode: http.StatusInternalServerError, Message: "boom"},
		"repos/o/b": map[string]any{"full_name": "o/b", "html_url": "u", "visibility": "public", "permissions": map[string]bool{"admin": true}},
		"repos/o/c": map[string]any{"full_name": "../bad", "html_url": "u", "visibility": "public", "permissions": map[string]bool{"triage": true}},
		"repos/o/d": map[string]any{"full_name": "o/d", "html_url": "u", "visibility": "internal", "permissions": map[string]bool{"maintain": true}},
		"repos/o/e": map[string]any{"full_name": "o/e", "html_url": "u", "visibility": "public", "permissions": map[string]bool{"pull": true}},
		"repos/o/f": map[string]any{"full_name": "o/f", "html_url": "u", "visibility": "public"},
	})
	r := &reader{c: fx.gh, host: "github.com"}
	n := &NibfinReport{Workers: []WorkerReport{
		{Repos: []Registration{{Repo: "o/a"}, {Repo: "o/b"}, {Repo: "O/B"}}},
		{Repos: []Registration{{Repo: "o/c"}, {Repo: "o/d"}, {Repo: "o/e"}, {Repo: "o/f"}, {Repo: "o/missing"}}},
	}}
	repos, err := r.registeredRepos(context.Background(), n)
	perms := map[string]string{}
	for _, x := range repos {
		p := ""
		if x.Permission != nil {
			p = *x.Permission
		}
		perms[x.Repo] = p
	}
	want := map[string]string{"o/b": "ADMIN", "o/c": "TRIAGE", "o/d": "MAINTAIN", "o/e": "READ", "o/f": ""}
	if len(perms) != len(want) || ecode(err) != op.CodeGitHubAPIFailed {
		t.Fatalf("repos = %v, %v", perms, err)
	}
	for k, v := range want {
		if perms[k] != v {
			t.Errorf("%s = %q", k, perms[k])
		}
	}
	other := &reader{c: fx.gh, host: "ghe.example.com"}
	if repos, _ := other.registeredRepos(context.Background(), n); len(repos) != 0 {
		t.Errorf("other host = %v", repos)
	}
}

func TestIssueJobsOrder(t *testing.T) {
	n := &NibfinReport{Path: PathWorker, Source: SourceHost, Workers: []WorkerReport{{Records: []WorkerRecord{
		{Repo: "o/r", Issue: 1, Stage: "shape", StartedAt: "2026-12-01T08:00:00Z", Result: "success"},
		{Repo: "o/r", Issue: 1, Stage: "scope", StartedAt: "bad", Result: "success"},
		{Repo: "o/r", Issue: 1, Stage: "deliver", StartedAt: "2026-12-01T09:00:00Z", Result: "success"},
	}}}}
	jobs, err := IssueJobs(n, nil, "o/r", 1)
	if err != nil || len(jobs) != 3 || jobs[0].Stage != "deliver" || jobs[2].Stage != "scope" {
		t.Errorf("jobs = %+v %v", jobs, err)
	}
	if _, err := (&NibfinReport{Path: PathWorker}).records(); ecode(err) != op.CodeWorkerMissing {
		t.Errorf("records without a Worker = %v", err)
	}
	if last, err := lastJob(n, "o/x"); last != nil || err != nil {
		t.Errorf("lastJob = %v %v", last, err)
	}
}

// An Issue's held job keeps the reason this host reports for it.
func TestIssueJobsReason(t *testing.T) {
	host := &op.NibfinHostReport{Jobs: []op.HostJobReport{{ID: "a", Repo: "o/r", Issue: 1, Stage: "route", State: "held", Code: "C", Reason: "why; next", StartedAt: "2026-12-01T08:00:00Z"}}}
	jobs, _ := IssueJobs(&NibfinReport{Path: PathWorker}, host, "O/R", 1)
	if len(jobs) != 1 || jobs[0].Reason != "why; next" || jobs[0].Code != "C" {
		t.Errorf("jobs = %+v", jobs)
	}
}

// ecode is the code of e, "" for nil.
func ecode(e *op.Error) string {
	if e == nil {
		return ""
	}
	return e.Code
}

// Without nibfin-host status still reports the Issues and the Worker; it
// reads no Actions and no workflow files.
func TestStatusWithoutHost(t *testing.T) {
	for _, view := range []string{"", "github.com/o/r"} {
		fx := setup(t, workerRoutes())
		res := run(t, view)
		m := decodeRes(t, res)
		n := m["nibfin"].(map[string]any)
		if m["schemaVersion"] != float64(3) || n["path"] != "worker" || n["source"] != "gist" || n["host"] != "absent" || n["error"] != nil {
			t.Errorf("%q: nibfin = %v", view, n)
		}
		var is map[string]any
		if view == "" {
			is = m["repos"].([]any)[0].(map[string]any)["issues"].([]any)[0].(map[string]any)
		} else {
			is = m["issues"].([]any)[0].(map[string]any)
		}
		if len(is["runs"].([]any)) != 0 || is["jobsError"] == nil || is["permission"] != nil {
			t.Errorf("%q: issue = %v", view, is)
		}
		noEarlierReads(t, fx)
		if err := validate(compileSchema(t), outputOf(t, res)); err != nil {
			t.Errorf("%q schema: %v", view, err)
		}
	}
}

func TestRealProbe(t *testing.T) {
	p := realProbe{&op.NibfinHostProbe{State: op.HostAbsent}}
	if s, e := p.State(); s != op.HostAbsent || e != nil {
		t.Errorf("probe = %v %v", s, e)
	}
	if _, err := p.Keys(context.Background()); op.Code(err) != op.CodeWorkerMissing {
		t.Errorf("key = %v", err)
	}
}

func TestWorkerPathPartial(t *testing.T) {
	setup(t, workerRoutes())
	probe := &fakeProbe{state: op.HostPresent, report: presentHost(), keys: ownKey("hk")}
	useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: probe, at: map[string]*fakeWorker{hostWorkerURL: hostWorker()}})
	var loads [][]string
	ctx := WithPartial(context.Background(), func(_ op.Result, loading []string) { loads = append(loads, loading) })
	for _, view := range []string{"", "github.com/o/r"} {
		loads = nil
		if _, _, err := op.ReadBack(ctx, New(op.RepoParams{Repo: view})); err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, l := range loads {
			for _, k := range l {
				seen[k] = true
			}
		}
		for _, k := range []string{"jobs", "nibfinRepos"} {
			if !seen[k] {
				t.Errorf("%q: %s never loading: %v", view, k, loads)
			}
		}
		if seen["runs"] || seen["image"] {
			t.Errorf("%q: keys status does not read are loading: %v", view, loads)
		}
	}
}

func (w *fakeWorker) UserStatus(_ context.Context, installation int64) (nibfinapp.WorkerStatus, error) {
	w.userReads = append(w.userReads, installation)
	return w.userStatus, w.userStatusErr
}

// Without nibfin-host a failed queue read is the queue's own error and the
// rest of the report stays; an empty list of installations has no queue to
// read; neither path sends a host key.
func TestGistQueueRead(t *testing.T) {
	in := []nibfinapp.UserInstallation{{ID: 10, Login: "acme", Type: "Organization", Repos: []string{"O/R"}}}
	refused := op.Errorf(op.CodeWorkerError, "Worker refused the user token")
	gw := &fakeWorker{url: gistWorkerURL, installations: in, userStatusErr: refused}
	useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: &fakeProbe{state: op.HostAbsent}, gist: []nibfinWorker{gw}})
	w := ReadNibfin(context.Background()).Workers[0]
	if w.Queue != nil || ecode(w.QueueError) != op.CodeWorkerError || ecode(w.StatusError) != op.CodeHostMissing || len(w.Repos) != 1 || w.ReposError != nil {
		t.Errorf("failed read = %+v", w)
	}
	if len(gw.userReads) != 1 || gw.userReads[0] != 10 || len(gw.keys) != 0 {
		t.Errorf("reads %v keys %q", gw.userReads, gw.keys)
	}

	gw = &fakeWorker{url: gistWorkerURL, installations: []nibfinapp.UserInstallation{}}
	useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: &fakeProbe{state: op.HostAbsent}, gist: []nibfinWorker{gw}})
	w = ReadNibfin(context.Background()).Workers[0]
	if w.Queue != nil || ecode(w.QueueError) != op.CodeAppNotInstalled || ecode(w.StatusError) != op.CodeHostMissing || len(gw.userReads) != 0 {
		t.Errorf("empty list = %+v", w)
	}
}
