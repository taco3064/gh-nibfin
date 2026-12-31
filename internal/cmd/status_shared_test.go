package cmd

import (
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

// A job that waits for a free place is printed with its station, in the
// Worker's queue and in the nibfin-host block, and each shared station has a
// line with what is known of it.
func TestStatusSharedStationText(t *testing.T) {
	five := 5
	var b strings.Builder
	writeWorkers(&b, status.NibfinReport{Workers: []status.WorkerReport{{
		URL: "https://w", Installation: 10, Repos: []status.Registration{{Repo: "o/r"}},
		Queue: &status.WorkerQueue{Queued: 2, HostsOnline: 2, HostsTotal: 2, SharedStations: []status.SharedStation{
			{Name: "box", Shared: &op.HostSlotCount{Total: 4, Busy: 3}, JobLimit: &five},
			{Name: "bare"},
		}},
		Jobs: []status.WorkerJob{
			{Repo: "o/r", Issue: 7, Stage: "deliver", State: "queued", Waiting: "STATION_FULL", Station: "box"},
			{Repo: "o/r", Issue: 8, Stage: "deliver", State: "queued", Waiting: "STATION_FULL"},
		},
	}}})
	yes := true
	writeNibfinHost(&b, status.NibfinReport{Host: op.HostPresent}, &op.NibfinHostReport{Installed: &yes, WaitingJobs: []op.HostJobReport{
		{Repo: "o/r", Issue: 9, Stage: "shape", State: "waiting", StartedAt: "s"},
	}})
	for _, want := range []string{
		"  station box: 3 busy of 4 concurrent jobs for this account; places shared with another account; job limit of the whole station: 5\n",
		"  station bare: places shared with another account\n",
		"  job o/r#7  deliver  queued on box: waits for a free place on this station\n",
		"  job o/r#8  deliver  queued: waits for a free place on this station\n",
		"  job o/r#9  shape  waiting since s: waits for a free place on this station\n",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, b.String())
		}
	}
}
