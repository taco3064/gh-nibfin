package live

import (
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

const liveJob = "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11"

// until returns the next event named name, skipping the others.
func (fx *fixture) until(name string) Event {
	fx.t.Helper()
	for {
		select {
		case e := <-fx.events:
			if e.Event == name {
				return e
			}
		case <-time.After(5 * time.Second):
			fx.t.Fatalf("no %s event", name)
			return Event{}
		}
	}
}

func workerFixture(t *testing.T, host string) *fixture {
	fx := newFixture(t)
	fx.nr = &status.NibfinReport{Path: status.PathWorker, Source: status.SourceHost, Host: host,
		Workers: []status.WorkerReport{{URL: "https://nibfin-42.octo.workers.dev", Repos: []status.Registration{}}}}
	if host == op.HostUnknown {
		fx.nr.Source = status.SourceGist
		fx.nr.HostError = op.AsError(op.Errorf(op.CodeMachineStopped, "fake is stopped"))
	}
	fx.feed = make(chan op.NibfinHostReport)
	return fx
}

func hostWith(jobs ...op.HostJobReport) op.NibfinHostReport {
	return op.NibfinHostReport{Slots: []op.HostSlot{{Provider: "claude", Total: 2, Busy: len(jobs)}}, Jobs: jobs}
}

func TestWatchFollowsNibfinHost(t *testing.T) {
	fx := workerFixture(t, op.HostPresent)
	fx.start()
	if e := fx.until("snapshot"); e.Result == nil {
		t.Fatal("no snapshot")
	}
	// The first document only reports; a job starting re-reads its Issue.
	fx.feed <- hostWith()
	if e := fx.until("nibfinHost"); e.Watching == nil || !*e.Watching || e.NibfinHost == nil {
		t.Fatalf("nibfinHost = %+v", e)
	}
	running := op.HostJobReport{ID: liveJob, Repo: "a/one", Issue: 3, Stage: "deliver", State: "running", StartedAt: "2026-11-25T10:01:00Z"}
	fx.feed <- hostWith(running)
	fx.until("nibfinHost")
	e := fx.until("issue")
	if e.Issue.Number != 3 || len(e.Issue.Jobs) != 1 || e.Issue.Jobs[0].ID != liveJob {
		t.Errorf("issue = %+v", e.Issue)
	}
	fx.mu.Lock()
	reads := fx.nibfinReads
	fx.mu.Unlock()
	if reads != 0 {
		t.Errorf("Workers re-read on a start: %d", reads)
	}
	// The job ends: the Worker is re-read once, then the Issue, which gets
	// the new record.
	fx.mu.Lock()
	calls := append([]string(nil), fx.calls...)
	fx.mu.Unlock()
	if len(calls) != 1 || calls[0] != "a/one#3" {
		t.Errorf("Issue re-reads = %v", calls)
	}
	fx.feed <- hostWith()
	fx.until("nibfinHost")
	n := fx.until("nibfin")
	if n.Nibfin == nil || len(n.Nibfin.Workers[0].Records) != 1 {
		t.Errorf("nibfin = %+v", n.Nibfin)
	}
	e = fx.until("issue")
	if len(e.Issue.Jobs) != 1 || e.Issue.Jobs[0].State != "done" {
		t.Errorf("issue after the end = %+v", e.Issue.Jobs)
	}
	// The feed ends: not live any more, and not restarted by a tick.
	fx.feedErr = op.Errorf(op.CodePodmanFailed, "feed ended")
	close(fx.feed)
	end := fx.until("nibfinHost")
	if end.Watching == nil || *end.Watching || op.Code(end.Error) != op.CodePodmanFailed {
		t.Errorf("end = %+v", end)
	}
	fx.tick()
	fx.drain()
	fx.mu.Lock()
	defer fx.mu.Unlock()
	if fx.follows != 1 {
		t.Errorf("follows %d", fx.follows)
	}
}

func TestWatchUnknownHostFollowsNothing(t *testing.T) {
	fx := workerFixture(t, op.HostUnknown)
	fx.start()
	fx.until("snapshot")
	e := fx.until("nibfinHost")
	if e.Watching == nil || *e.Watching || op.Code(e.Error) != op.CodeMachineStopped {
		t.Errorf("nibfinHost = %+v", e)
	}
	fx.tick()
	fx.drain()
	fx.mu.Lock()
	defer fx.mu.Unlock()
	if fx.follows != 0 {
		t.Errorf("follows %d", fx.follows)
	}
}

func TestWatchAbsentHostFollowsNothing(t *testing.T) {
	fx := workerFixture(t, op.HostAbsent)
	fx.start()
	fx.until("snapshot")
	fx.tick()
	for _, e := range fx.drain() {
		if e.Event == "nibfinHost" {
			t.Errorf("event %+v", e)
		}
	}
	fx.mu.Lock()
	defer fx.mu.Unlock()
	if fx.follows != 0 {
		t.Errorf("follows %d", fx.follows)
	}
}

func TestJobChanges(t *testing.T) {
	a := op.HostJobReport{ID: "a", Repo: "O/R", Issue: 1, State: "running"}
	b := op.HostJobReport{ID: "b", Repo: "o/r", SHA: "x", State: "running"}
	held := a
	held.State, held.Code = "held", "HOST_GIT_FAILED"
	why, other := held, held
	why.Reason, other.Reason = "one", "two"
	for _, tc := range []struct {
		name      string
		prev, cur *op.NibfinHostReport
		keys      int
		ended     bool
	}{
		{"first", nil, &op.NibfinHostReport{Jobs: []op.HostJobReport{a}}, 0, false},
		{"start", &op.NibfinHostReport{}, &op.NibfinHostReport{Jobs: []op.HostJobReport{a, b}}, 1, false},
		{"held", &op.NibfinHostReport{Jobs: []op.HostJobReport{a}}, &op.NibfinHostReport{Jobs: []op.HostJobReport{held}}, 1, true},
		{"commit job ends", &op.NibfinHostReport{Jobs: []op.HostJobReport{b}}, &op.NibfinHostReport{}, 0, true},
		{"new reason", &op.NibfinHostReport{Jobs: []op.HostJobReport{why}}, &op.NibfinHostReport{Jobs: []op.HostJobReport{other}}, 1, false},
		{"same reason", &op.NibfinHostReport{Jobs: []op.HostJobReport{why}}, &op.NibfinHostReport{Jobs: []op.HostJobReport{why}}, 0, false},
		{"same", &op.NibfinHostReport{Jobs: []op.HostJobReport{a}}, &op.NibfinHostReport{Jobs: []op.HostJobReport{a}}, 0, false},
	} {
		keys, ended := jobChanges(tc.prev, tc.cur)
		if len(keys) != tc.keys || ended != tc.ended {
			t.Errorf("%s: %v %v", tc.name, keys, ended)
		}
	}
}
