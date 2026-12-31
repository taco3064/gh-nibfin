package nibfinapp

import (
	"context"
	"testing"
)

// A queued job that waits for a free place keeps its station's name; a name
// that is not well formed is left out and the job stays listed. A running
// job has no such name.
func TestHostStatusStationOfWaitingJob(t *testing.T) {
	serve(t, 200, `{"jobs":[
{"repo":"o/r","issue":1,"stage":"deliver","state":"queued","waiting":"STATION_FULL","station":"box"},
{"repo":"o/r","issue":2,"stage":"deliver","state":"queued","waiting":"STATION_FULL"},
{"repo":"o/r","issue":3,"stage":"deliver","state":"queued","waiting":"STATION_FULL","station":"a b"},
{"repo":"o/r","issue":4,"stage":"deliver","state":"queued","waiting":"STATION_FULL","station":7},
{"repo":"o/r","issue":5,"stage":"deliver","state":"running","host":"box","online":true,"station":"box"}]}`)
	st, err := HostStatus(context.Background(), 5, "hk_a")
	if err != nil || st.InvalidItems != 0 || len(st.Jobs) != 5 {
		t.Fatalf("jobs %+v, invalid %d, %v", st.Jobs, st.InvalidItems, err)
	}
	for i, want := range []string{"box", "", "", "", ""} {
		if st.Jobs[i].Station != want {
			t.Errorf("job %d station %q, want %q", i+1, st.Jobs[i].Station, want)
		}
	}
}

// A station's job limit and whether its places are shared are read apart, so
// a wrong value counts as not sent and leaves the rest of the station.
func TestHostStatusSharedStation(t *testing.T) {
	serve(t, 200, `{"hosts":[
{"name":"a","online":true,"jobLimit":5,"sharesPlaces":true,"busy":1},
{"name":"b","online":true,"jobLimit":0,"sharesPlaces":false},
{"name":"c","online":true},
{"name":"d","online":true,"jobLimit":-1,"sharesPlaces":"yes","busy":2},
{"name":"e","online":true,"jobLimit":"5","sharesPlaces":1}]}`)
	st, err := HostStatus(context.Background(), 5, "hk_a")
	if err != nil || st.Invalid != 0 || len(st.Hosts) != 5 {
		t.Fatalf("hosts %+v, invalid %d, %v", st.Hosts, st.Invalid, err)
	}
	a, b := st.Hosts[0], st.Hosts[1]
	if a.JobLimit == nil || *a.JobLimit != 5 || a.SharesPlaces == nil || !*a.SharesPlaces {
		t.Errorf("shared station %+v", a)
	}
	if b.JobLimit == nil || *b.JobLimit != 0 || b.SharesPlaces == nil || *b.SharesPlaces {
		t.Errorf("station of its own %+v", b)
	}
	for _, h := range st.Hosts[2:] {
		if h.JobLimit != nil || h.SharesPlaces != nil {
			t.Errorf("station %s reads %v %v", h.Name, h.JobLimit, h.SharesPlaces)
		}
	}
	if st.Hosts[3].Busy != 2 {
		t.Errorf("busy %d", st.Hosts[3].Busy)
	}
}
