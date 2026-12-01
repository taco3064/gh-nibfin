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
	h.Runners = op.RunnersReport{Runners: []op.RunnerState{}}
	h.NibfinHost = &op.NibfinHostReport{Installed: &yes, Service: "active", Image: digestA, Name: "box",
		Link:  &op.HostLink{State: "connected", Since: "2026-12-01T10:00:00Z"},
		Slots: []op.HostSlot{{Provider: "claude", Total: 2, Busy: 1}},
		Jobs: []op.HostJobReport{
			{ID: "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11", Repo: "o/r", Issue: 7, Stage: "deliver", State: "running", StartedAt: "2026-12-01T10:05:00Z"},
			{ID: "1c9f7d2f-5d2b-4a7f-8b4a-3a2c7a1dae22", Repo: "o/r", SHA: "0123456789abcdef0123456789abcdef01234567", Stage: "finish", State: "held", Code: "HOST_GIT_FAILED", StartedAt: "2026-12-01T10:06:00Z"},
		}}
	return h
}

func TestStatusWorkerPersonText(t *testing.T) {
	n := status.NibfinReport{Path: status.PathWorker, Source: status.SourceHost, Host: op.HostPresent, Workers: []status.WorkerReport{{
		URL: "https://nibfin-42.octo.workers.dev", Owner: "octo", Queue: &status.WorkerQueue{Queued: 3, Running: 1, HostsOnline: 1, HostsTotal: 2},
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
		"  slots claude: 1 busy of 2\n",
		"  job o/r#7  deliver  running since 2026-12-01T10:05:00Z\n",
		"  job o/r@0123456789ab  finish  held since 2026-12-01T10:06:00Z (HOST_GIT_FAILED)\n",
		"Worker https://nibfin-42.octo.workers.dev (octo)\n  queue: 3 queued, 1 running; hosts: 1 of 2 online\n",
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
		t.Errorf("earlier sections on the Worker path:\n%s", out)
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
		{op.HostAbsent, []string{"nibfin-host: none on this machine (gh nibfin runner add sets it up)\n", "note: this machine has no nibfin-host yet; run gh nibfin runner add\n"}},
	} {
		n := status.NibfinReport{Path: status.PathWorker, Source: status.SourceGist, Host: tc.host,
			Error: &op.Error{Code: op.CodeWorkerMissing, Err: errStop},
			Workers: []status.WorkerReport{{URL: "https://nibfin-9.acme.workers.dev", Repos: []status.Registration{},
				QueueError: &op.Error{Code: op.CodeWorkerError, Err: errStop}, StatusError: &op.Error{Code: op.CodeHostMissing, Err: errStop}}}}
		if tc.host == op.HostUnknown {
			n.HostError = e
			n.Note = "this machine's nibfin-host could not be read: stop; the Nibfin job records and queue details need it"
		} else {
			n.Note = "this machine has no nibfin-host yet; run gh nibfin runner add"
		}
		r := op.Result{"nibfin": n, "host": h, "latestImage": status.LatestImage{Ref: digestA}, "repo": "github.com/o/r",
			"registered": no, "lastJobError": &op.Error{Code: op.CodeHostMissing, Err: errStop},
			"issues": []status.Issue{{Number: 1, Title: "One", Jobs: []status.IssueJob{}, JobsError: &op.Error{Code: op.CodeHostMissing, Err: errStop}}}}
		out, _ := runStatus(t, []string{"status", "-R", "o/r"}, r)
		for _, want := range append(tc.want,
			"nibfin: worker_missing: stop\n",
			"Worker https://nibfin-9.acme.workers.dev\n  queue: worker_error: stop\n  job records: host_missing: stop\n  registered: none (gh nibfin init registers a repository)\n",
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
	r["lastJob"] = nil
	delete(r, "lastJob")
	delete(r, "registered")
	out, _ = runStatus(t, []string{"status", "-R", "o/r"}, r)
	if !strings.Contains(out, "last job: none in the last 24 hours\n") || strings.Contains(out, "registered:") {
		t.Errorf("unknown registration:\n%s", out)
	}
	// An installed host without slots, stopped.
	h = workerHost()
	h.NibfinHost.Slots, h.NibfinHost.Jobs, h.NibfinHost.Link = nil, nil, nil
	var b strings.Builder
	writeNibfinHost(&b, n, h.NibfinHost)
	if !strings.Contains(b.String(), "Worker not running\n  slots: none\n") {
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
