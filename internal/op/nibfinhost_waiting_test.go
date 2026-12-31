package op

import (
	"testing"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// A job that waits for a free place is listed apart from the running and held
// ones and is no error; an invalid one is still left out and reported.
func TestWaitingJobReport(t *testing.T) {
	st, err := runners.DecodeStatus([]byte(`{"jobs":[
{"id":"` + jobA + `","repo":"o/r","issue":7,"stage":"deliver","state":"waiting","startedAt":"2026-12-01T10:00:00Z"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	r := NibfinHostReport{}.withStatus(st)
	want := HostJobReport{ID: jobA, Repo: "o/r", Issue: 7, Stage: "deliver", State: "waiting", StartedAt: "2026-12-01T10:00:00Z"}
	if r.Error != nil || len(r.Jobs) != 0 || len(r.WaitingJobs) != 1 || r.WaitingJobs[0] != want {
		t.Errorf("jobs %+v, waiting %+v, error %v", r.Jobs, r.WaitingJobs, r.Error)
	}

	// The next status replaces the waiting ones.
	if next := r.withStatus(runners.HostStatus{}); next.WaitingJobs != nil {
		t.Errorf("waiting %+v", next.WaitingJobs)
	}

	st.Jobs[0].Repo = "o/r/x"
	if r = (NibfinHostReport{}).withStatus(st); r.Error == nil || len(r.WaitingJobs) != 0 {
		t.Errorf("waiting %+v, error %v", r.WaitingJobs, r.Error)
	}
}
