package live

import (
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// Which changes of a job that waits for a free place read the Workers and
// the job's Issue again.
func TestJobChangesWaiting(t *testing.T) {
	waiting := op.HostJobReport{ID: "a", Repo: "o/r", Issue: 1, State: "waiting", StartedAt: "1"}
	running, held, noIssue := waiting, waiting, waiting
	running.State, running.StartedAt = "running", "2"
	held.State, held.Code = "held", "C"
	noIssue.Issue = 0
	in := func(jobs ...op.HostJobReport) *op.NibfinHostReport {
		r := &op.NibfinHostReport{}
		for _, j := range jobs {
			if j.State == "waiting" {
				r.WaitingJobs = append(r.WaitingJobs, j)
			} else {
				r.Jobs = append(r.Jobs, j)
			}
		}
		return r
	}
	for _, tc := range []struct {
		name      string
		prev, cur *op.NibfinHostReport
		keys      int
		workers   bool
	}{
		{"first", nil, in(waiting), 0, false},
		{"begins to wait", in(), in(waiting), 1, true},
		{"starts after waiting", in(waiting), in(running), 1, true},
		{"held after waiting", in(waiting), in(held), 1, true},
		{"back to waiting", in(running), in(waiting), 1, true},
		{"taken back while waiting", in(waiting), in(), 1, true},
		{"still waiting", in(waiting), in(waiting), 0, false},
		{"begins to wait without an Issue", in(), in(noIssue), 0, true},
		{"leaves without an Issue", in(noIssue), in(), 0, true},
	} {
		keys, workers := jobChanges(tc.prev, tc.cur)
		if len(keys) != tc.keys || workers != tc.workers {
			t.Errorf("%s: %v %v", tc.name, keys, workers)
		}
	}
}

// A waiting job that starts reads the Workers again before its Issue, so it
// is not left shown as queued on the station.
func TestWatchReadsWorkersWhenAWaitingJobStarts(t *testing.T) {
	fx := workerFixture(t, op.HostPresent)
	fx.start()
	fx.until("snapshot")
	job := op.HostJobReport{ID: liveJob, Repo: "a/one", Issue: 3, Stage: "deliver", State: "waiting", StartedAt: "2026-11-25T10:01:00Z"}
	waiting := hostWith()
	waiting.WaitingJobs = []op.HostJobReport{job}
	fx.feed <- waiting
	fx.until("nibfinHost")
	job.State = "running"
	fx.feed <- hostWith(job)
	fx.until("nibfinHost")
	var order []string
	for len(order) < 2 {
		if e := fx.next(); e.Event == "nibfin" || e.Event == "issue" {
			order = append(order, e.Event)
		}
	}
	if order[0] != "nibfin" || order[1] != "issue" {
		t.Errorf("order %v", order)
	}
}
