package status

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// sharedWorkerStatus is an answer with a shared station, one of the account's
// own, an offline one and a job that waits for a free place.
func sharedWorkerStatus() nibfinapp.WorkerStatus {
	five := 5
	return nibfinapp.WorkerStatus{Queued: 1,
		Hosts: []nibfinapp.WorkerHost{
			{Name: "box", Login: "octo", Online: true, Slots: map[string]int{}, Shared: &op.HostSlotCount{Total: 4, Busy: 3}, JobLimit: &five, SharesPlaces: boolp(true)},
			{Name: "own", Login: "octo", Online: true, Slots: map[string]int{}, JobLimit: &five, SharesPlaces: boolp(false)},
			{Name: "off", Login: "octo", Slots: map[string]int{}, SharesPlaces: boolp(true)},
		},
		Jobs: []nibfinapp.WorkerJob{{Repo: "o/r", Issue: 7, Stage: "deliver", State: "queued", Waiting: "STATION_FULL", Station: "box"}},
	}
}

// The queue lists the online stations with shared places, on both sources,
// and the host source adds each station's facts and the waiting job's station.
func TestSharedStations(t *testing.T) {
	const listed = `"sharedStations":[{"name":"box","login":"octo","shared":{"total":4,"busy":3},"jobLimit":5}]`
	gist, err := json.Marshal(queueOf(sharedWorkerStatus()))
	if err != nil || !strings.Contains(string(gist), listed) {
		t.Errorf("queue %s %v", gist, err)
	}

	setup(t, workerRoutes())
	w := hostWorker()
	w.status = sharedWorkerStatus()
	probe := &fakeProbe{state: op.HostPresent, report: presentHost(), keys: ownKey("hk")}
	useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: probe, at: map[string]*fakeWorker{hostWorkerURL: w}})
	res := run(t, "")
	b, err := json.Marshal(res["nibfin"].(NibfinReport).Workers[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{listed, `"jobLimit":5,"sharesPlaces":true`, `"sharesPlaces":false`, `"waiting":"STATION_FULL","station":"box"`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("worker lacks %s: %s", s, b)
		}
	}
	if err := validate(compileSchema(t), outputOf(t, res)); err != nil {
		t.Errorf("schema: %v", err)
	}

	// Without the new facts the queue is as before.
	old := sharedWorkerStatus()
	for i := range old.Hosts {
		old.Hosts[i].JobLimit, old.Hosts[i].SharesPlaces = nil, nil
	}
	if b, _ := json.Marshal(queueOf(old)); strings.Contains(string(b), "sharedStations") {
		t.Errorf("queue %s", b)
	}
}
