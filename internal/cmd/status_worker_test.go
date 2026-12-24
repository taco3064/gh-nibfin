package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

func workerHost() op.HostReport {
	yes := true
	h := hostReport()
	h.NibfinHost = &op.NibfinHostReport{Installed: &yes, Service: "active", Image: digestA, Name: "box",
		Link:   &op.HostLink{State: "connected", Since: "2026-12-01T10:00:00Z"},
		Shared: &op.HostSlotCount{Total: 2, Busy: 1}, JobsAuto: true,
		Slots: []op.HostSlot{{Provider: "claude", Total: 2, Busy: 1}, {Provider: "codex", Total: 2}},
		Jobs: []op.HostJobReport{
			{ID: "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11", Repo: "o/r", Issue: 7, Stage: "deliver", State: "running", StartedAt: "2026-12-01T10:05:00Z"},
			{ID: "1c9f7d2f-5d2b-4a7f-8b4a-3a2c7a1dae22", Repo: "o/r", SHA: "0123456789abcdef0123456789abcdef01234567", Stage: "finish", State: "held", Code: "HOST_GIT_FAILED", StartedAt: "2026-12-01T10:06:00Z"},
		}}
	return h
}

func TestStatusWorkerPersonText(t *testing.T) {
	n := status.NibfinReport{Path: status.PathWorker, Source: status.SourceHost, Host: op.HostPresent, Build: "abc123", Workers: []status.WorkerReport{{
		URL: "https://nibfin-42.octo.workers.dev", Installation: 10, Owner: "octo", Queue: &status.WorkerQueue{Queued: 3, Running: 1, HostsOnline: 1, HostsTotal: 2, Shared: &op.HostSlotCount{Total: 4, Busy: 1}},
		Repos: []status.Registration{{Repo: "o/r", By: "octo", At: "2026-11-30T00:00:00Z"}},
	}}}
	r := op.Result{
		"schemaVersion": status.SchemaVersion, "nibfin": n, "host": workerHost(),
		"latestImage": status.LatestImage{Ref: digestA}, "githubHost": "github.com", "user": "me",
		"repos": []status.RepoIssues{{Repo: "o/r", Issues: []status.Issue{{Number: 7, Title: "Seven", Jobs: []status.IssueJob{
			{Stage: "deliver", State: "running", StartedAt: "2026-12-01T10:05:00Z", ID: "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11"},
			{Stage: "shape", State: "done", Result: "success", Host: "box", StartedAt: "2026-12-01T09:00:00Z", EndedAt: "2026-12-01T09:10:00Z"},
		}}}}},
	}
	out, _ := runStatus(t, []string{"status"}, r)
	for _, want := range []string{
		"nibfin-host: box active, image sha256:aaaaaaaaaaaa, Worker connected since 2026-12-01T10:00:00Z\n",
		"  station: 2 concurrent jobs (automatic), 1 busy (claude 1, codex 0)\n",
		"  job o/r#7  deliver  running since 2026-12-01T10:05:00Z\n",
		"  job o/r@0123456789ab  finish  held since 2026-12-01T10:06:00Z (HOST_GIT_FAILED)\n",
		"Nibfin Worker https://nibfin-42.octo.workers.dev (build abc123)\ninstallation 10 (octo)\n  queue: 3 queued, 1 running; stations: 1 of 2 online; concurrent jobs: 1 busy of 4\n",
		"  registered: o/r (by octo at 2026-11-30T00:00:00Z)\n",
		"\no/r\n  #7 Seven\n",
		"    job deliver running here since 2026-12-01T10:05:00Z (log: gh nibfin dashboard)\n",
		"    job shape success on box, 2026-12-01T09:00:00Z to 2026-12-01T09:10:00Z\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "runners") || strings.Contains(out, "o/r  image") {
		t.Errorf("Actions runners or pinned images:\n%s", out)
	}
}

// A held job's reason is on its own line below the job's, in the host part and
// under the Issue; a job without one, or a running job, gets no such line.
func TestStatusHeldReasonText(t *testing.T) {
	held := status.IssueJob{Stage: "route", State: "held", Code: "GITHUB_READ_FAILED", StartedAt: "s", Reason: "GitHub \x1b[31manswered\n502; retry"}
	bare := status.IssueJob{Stage: "shape", State: "held", Code: "C", StartedAt: "s"}
	running := status.IssueJob{Stage: "scope", State: "running", StartedAt: "s", Reason: "stale"}
	var b strings.Builder
	writeJobs(&b, status.Issue{Jobs: []status.IssueJob{held, bare, running}})
	want := "    job route held here since s (GITHUB_READ_FAILED) (log: gh nibfin dashboard)\n" +
		"      reason: GitHub [31manswered502; retry\n" +
		"    job shape held here since s (C) (log: gh nibfin dashboard)\n" +
		"    job scope running here since s (log: gh nibfin dashboard)\n"
	if b.String() != want {
		t.Errorf("issue jobs:\n%s\nwant:\n%s", b.String(), want)
	}
	b.Reset()
	yes := true
	writeNibfinHost(&b, status.NibfinReport{Host: op.HostPresent}, &op.NibfinHostReport{Installed: &yes, Jobs: []op.HostJobReport{
		{Repo: "acme/app", Issue: 7, Stage: "route", State: "held", Code: "GITHUB_READ_FAILED", StartedAt: "s", Reason: "GitHub answered 502; retry"},
		{Repo: "acme/app", Stage: "verify", State: "held", Code: "C", StartedAt: "s"},
	}})
	want = "  job acme/app#7  route  held since s (GITHUB_READ_FAILED)\n" +
		"    reason: GitHub answered 502; retry\n" +
		"  job acme/app  verify  held since s (C)\n"
	if !strings.HasSuffix(b.String(), want) {
		t.Errorf("host jobs:\n%s\nwant the end:\n%s", b.String(), want)
	}
}

func TestStatusWorkerJobsText(t *testing.T) {
	yes, no := true, false
	wr := status.WorkerReport{
		URL: "https://nibfin-42.octo.workers.dev", Installation: 10, Owner: "octo", Queue: &status.WorkerQueue{Queued: 3, Running: 2, HostsOnline: 1, HostsTotal: 2},
		Jobs: []status.WorkerJob{
			{Repo: "acme/app", Issue: 5, Stage: "deliver", State: "running", Host: "laptop", Online: &no, Waiting: "HOST_OFFLINE"},
			{Repo: "acme/app", Issue: 5, Stage: "route", State: "queued", Waiting: "EARLIER_JOB"},
			{Repo: "acme/app", Issue: 6, Stage: "shape", State: "running", Host: "desktop", Online: &yes},
			{Repo: "acme/app", SHA: "0123456789abcdef0123456789abcdef01234567", Stage: "route", State: "queued", Waiting: "NO_HOST"},
			{Repo: "acme/app", Issue: 8, Stage: "scope", State: "queued", Waiting: "NO_FREE_SLOT"},
			{Repo: "acme/app", Issue: 9, Stage: "scope", State: "queued", Waiting: "NEXT_EVENT"},
			{Repo: "acme/app", Issue: 10, Stage: "scope", State: "queued", Waiting: "LATER_CODE"},
			{Repo: "acme/app", Stage: "verify", State: "queued", Waiting: "EARLIER_JOB"},
		},
		JobsError:   &op.Error{Code: op.CodeWorkerError, Err: errStop},
		Diagnostics: []status.WorkerDiagnostic{{Repo: "acme/app", Code: "OFFLINE_REQUEUE_INVALID", Message: "offlineRequeueMinutes is wrong. The default of 60 minutes applies."}},
	}
	var b strings.Builder
	writeWorkers(&b, status.NibfinReport{Workers: []status.WorkerReport{wr}})
	want := "Nibfin Worker https://nibfin-42.octo.workers.dev\ninstallation 10 (octo)\n" +
		"  queue: 3 queued, 2 running; stations: 1 of 2 online\n" +
		"  job acme/app#5  deliver  running on laptop (offline): waits for this station to come back, or to be taken back after the offline limit\n" +
		"  job acme/app#5  route  queued: waits for an earlier job of the same Issue, commit or verification line\n" +
		"  job acme/app#6  shape  running on desktop (online)\n" +
		"  job acme/app@0123456789ab  route  queued: waits for a station that may run it to connect\n" +
		"  job acme/app#8  scope  queued: waits for a free job on a connected station\n" +
		"  job acme/app#9  scope  queued: starts with the next event the Worker handles\n" +
		"  job acme/app#10  scope  queued: LATER_CODE\n" +
		"  job acme/app  verify  queued: waits for an earlier job of the same Issue, commit or verification line\n" +
		"  jobs: worker_error: stop\n" +
		"  diagnostic acme/app: offlineRequeueMinutes is wrong. The default of 60 minutes applies. (OFFLINE_REQUEUE_INVALID)\n" +
		"  registered: none (gh nibfin init registers a repository)\n"
	if b.String() != want {
		t.Errorf("text:\n%s\nwant:\n%s", b.String(), want)
	}
	// An earlier Worker and an empty queue print the counts only.
	for _, jobs := range [][]status.WorkerJob{nil, {}} {
		wr.Jobs, wr.JobsError, wr.Diagnostics = jobs, nil, nil
		b.Reset()
		writeWorkers(&b, status.NibfinReport{Workers: []status.WorkerReport{wr}})
		want = "Nibfin Worker https://nibfin-42.octo.workers.dev\ninstallation 10 (octo)\n  queue: 3 queued, 2 running; stations: 1 of 2 online\n  registered: none (gh nibfin init registers a repository)\n"
		if b.String() != want {
			t.Errorf("text without items:\n%s", b.String())
		}
	}
}

func TestStatusWorkerRepoAndGistText(t *testing.T) {
	no := false
	e := &op.Error{Code: op.CodeMachineStopped, Err: errStop}
	h := workerHost()
	h.NibfinHost = &op.NibfinHostReport{Error: e}
	for _, tc := range []struct {
		host string
		want []string
	}{
		{op.HostUnknown, []string{"nibfin-host: unknown: machine_stopped: stop\n", "note: this machine's nibfin-host could not be read"}},
		{op.HostAbsent, []string{"nibfin-host: none on this machine (gh nibfin station add sets it up)\n", "note: this machine has no nibfin-host yet; run gh nibfin station add to see the job records, the queued and running jobs and the Worker's diagnostics\n"}},
	} {
		n := status.NibfinReport{Path: status.PathWorker, Source: status.SourceGist, Host: tc.host,
			Error: &op.Error{Code: op.CodeWorkerMissing, Err: errStop},
			Workers: []status.WorkerReport{{URL: "https://nibfin-9.acme.workers.dev", Repos: []status.Registration{},
				QueueError: &op.Error{Code: op.CodeWorkerError, Err: errStop}, StatusError: &op.Error{Code: op.CodeHostMissing, Err: errStop}}}}
		if tc.host == op.HostUnknown {
			n.HostError = e
			n.Note = "this machine's nibfin-host could not be read: stop; the Nibfin job records and queue details need it"
		} else {
			n.Note = "this machine has no nibfin-host yet; run gh nibfin station add to see the job records, the queued and running jobs and the Worker's diagnostics"
		}
		r := op.Result{"nibfin": n, "host": h, "latestImage": status.LatestImage{Ref: digestA}, "repo": "github.com/o/r",
			"registered": no, "lastJobError": &op.Error{Code: op.CodeHostMissing, Err: errStop},
			"issues": []status.Issue{{Number: 1, Title: "One", Jobs: []status.IssueJob{}, JobsError: &op.Error{Code: op.CodeHostMissing, Err: errStop}}}}
		out, _ := runStatus(t, []string{"status", "-R", "o/r"}, r)
		for _, want := range append(tc.want,
			"nibfin: worker_missing: stop\n",
			"Nibfin Worker https://nibfin-9.acme.workers.dev\n  queue: worker_error: stop\n  job records: host_missing: stop\n  registered: none (gh nibfin init registers a repository)\n",
			"registered: no (gh nibfin init registers it)\n",
			"last job: host_missing: stop\n",
			"  #1 One\n    jobs: host_missing: stop\n") {
			if !strings.Contains(out, want) {
				t.Errorf("%s: output lacks %q:\n%s", tc.host, want, out)
			}
		}
	}
	// A registered repository with its last job.
	n := status.NibfinReport{Path: status.PathWorker, Source: status.SourceHost, Host: op.HostPresent}
	r := op.Result{"nibfin": n, "host": workerHost(), "latestImage": status.LatestImage{Ref: digestA}, "repo": "github.com/o/r",
		"registered": true, "registration": status.Registration{Repo: "o/r", By: "octo"},
		"lastJob": status.WorkerRecord{Repo: "o/r", Issue: 7, Stage: "shape", Host: "box", EndedAt: "t", Result: "success"}}
	out, _ := runStatus(t, []string{"status", "-R", "o/r"}, r)
	for _, want := range []string{"registered: yes (by octo)\n", "last job: o/r#7 shape success on box at t\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// A job stopped by its closed Issue reads as a stop in the Issue's jobs
	// and in the last job; another code stays as it is, and the JSON keeps
	// the result.
	r["lastJob"] = status.WorkerRecord{Repo: "o/r", Issue: 7, Stage: "shape", Host: "box", EndedAt: "t", Result: "ISSUE_CLOSED"}
	r["issues"] = []status.Issue{{Number: 7, Title: "Seven", Jobs: []status.IssueJob{
		{Stage: "shape", State: "done", Result: "ISSUE_CLOSED", Host: "box", StartedAt: "s", EndedAt: "t"},
		{Stage: "scope", State: "done", Result: "JOB_FAILED", Host: "box", StartedAt: "s", EndedAt: "t"},
	}}}
	out, _ = runStatus(t, []string{"status", "-R", "o/r"}, r)
	for _, want := range []string{
		"last job: o/r#7 shape stopped: Issue closed on box at t\n",
		"    job shape stopped: Issue closed on box, s to t\n",
		"    job scope JOB_FAILED on box, s to t\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	out, _ = runStatus(t, []string{"status", "-R", "o/r", "--json"}, r)
	if !strings.Contains(out, `"ISSUE_CLOSED"`) || strings.Contains(out, "stopped: Issue closed") {
		t.Errorf("json:\n%s", out)
	}
	delete(r, "issues")
	// A verify job names only its repository, as the host's job and as the
	// last job.
	r["lastJob"] = status.WorkerRecord{Repo: "o/r", Stage: "verify", Host: "box", EndedAt: "t", Result: "success"}
	out, _ = runStatus(t, []string{"status", "-R", "o/r"}, r)
	if !strings.Contains(out, "last job: o/r verify success on box at t\n") {
		t.Errorf("verify last job:\n%s", out)
	}
	var v strings.Builder
	installed := true
	writeNibfinHost(&v, n, &op.NibfinHostReport{Installed: &installed, Jobs: []op.HostJobReport{{Repo: "o/r", Stage: "verify", State: "running", StartedAt: "t"}}})
	if !strings.Contains(v.String(), "  job o/r  verify  running since t\n") {
		t.Errorf("verify host job: %s", v.String())
	}
	r["lastJob"] = nil
	delete(r, "lastJob")
	delete(r, "registered")
	out, _ = runStatus(t, []string{"status", "-R", "o/r"}, r)
	if !strings.Contains(out, "last job: none in the last 24 hours\n") || strings.Contains(out, "registered:") {
		t.Errorf("unknown registration:\n%s", out)
	}
	// An installed host without slots, stopped.
	h = workerHost()
	h.NibfinHost.Shared, h.NibfinHost.Slots, h.NibfinHost.Jobs, h.NibfinHost.Link = nil, nil, nil, nil
	var b strings.Builder
	writeNibfinHost(&b, n, h.NibfinHost)
	if !strings.Contains(b.String(), "Worker not running\n  jobs: none\n") {
		t.Errorf("no slots: %s", b.String())
	}
	b.Reset()
	writeNibfinHost(&b, status.NibfinReport{Host: op.HostUnknown}, nil)
	if b.String() != "nibfin-host: unknown\n" {
		t.Errorf("unknown = %q", b.String())
	}
}

func TestNibfinHostReadsNeedTheCaller(t *testing.T) {
	old := readCaller
	t.Cleanup(func() { readCaller = old })
	readCaller = func(context.Context) (op.Caller, error) {
		return op.Caller{}, op.Errorf(op.CodeAuthUnavailable, "no login")
	}
	if _, _, err := readJobLog(context.Background(), "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11"); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("log = %v", err)
	}
	if err := followHost(context.Background(), func(op.NibfinHostReport) {}); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("follow = %v", err)
	}
	readCaller = func(context.Context) (op.Caller, error) { return op.Caller{ID: 42}, nil }
	if _, _, err := readJobLog(context.Background(), "not-a-uuid"); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("bad id = %v", err)
	}
}

// Verification slots print apart from the Runner slots, and only when
// reported.
func TestStatusVerificationSlotsText(t *testing.T) {
	yes := true
	text := func(host *op.HostSlotCount, queue *op.HostSlotCount) string {
		var b strings.Builder
		writeNibfinHost(&b, status.NibfinReport{Host: op.HostPresent}, &op.NibfinHostReport{Installed: &yes, Verification: host})
		writeWorkers(&b, status.NibfinReport{Workers: []status.WorkerReport{{URL: "u", Queue: &status.WorkerQueue{HostsTotal: 1, Verification: queue}}}})
		return b.String()
	}
	got := text(&op.HostSlotCount{Total: 2, Busy: 1}, &op.HostSlotCount{Total: 5, Busy: 3})
	for _, want := range []string{"\n  verification jobs: 1 busy of 2\n", "stations: 0 of 1 online; verification jobs: 3 busy of 5\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if got := text(nil, nil); strings.Contains(got, "verification") {
		t.Errorf("absent:\n%s", got)
	}
}

// Without a station the text shows the queue read with the App user token and
// says why the job records are missing.
func TestStatusWorkerGistQueueText(t *testing.T) {
	n := status.NibfinReport{Path: status.PathWorker, Source: status.SourceGist, Host: op.HostAbsent,
		Note: "this machine has no nibfin-host yet; run gh nibfin station add to see the job records, the queued and running jobs and the Worker's diagnostics",
		Workers: []status.WorkerReport{{URL: "https://nibfin-9.acme.workers.dev", Installation: 10, Owner: "acme", OwnerType: "Organization", Repos: []status.Registration{},
			Queue:       &status.WorkerQueue{Queued: 2, Running: 1, HostsOnline: 1, HostsTotal: 2},
			StatusError: &op.Error{Code: op.CodeHostMissing, Err: errStop}}}}
	r := op.Result{"nibfin": n, "host": workerHost(), "latestImage": status.LatestImage{Ref: digestA}}
	out, _ := runStatus(t, []string{"status"}, r)
	for _, want := range []string{"  queue: 2 queued, 1 running; stations: 1 of 2 online", "  job records: host_missing: stop\n", "gh nibfin station add"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "queue: host_missing") {
		t.Errorf("queue shown as an error:\n%s", out)
	}
}
