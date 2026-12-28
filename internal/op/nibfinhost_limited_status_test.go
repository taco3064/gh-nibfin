package op

import (
	"context"
	"path/filepath"
	"testing"
)

// status reports a station limited to named repositories with the Worker URL
// and link of its only connection, which the station has instead of a default
// one.
func TestLimitedStationStatusLink(t *testing.T) {
	job := `"jobs":[{"id":"0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11","repo":"o/r","issue":3,"stage":"deliver","provider":"claude","state":"running","startedAt":"2026-01-01T00:00:00Z"}]`
	for name, state := range map[string]string{"idle": "connected", "revoked": "key-refused", "an unreachable Worker": "connecting"} {
		t.Run(name, func(t *testing.T) {
			n, _ := limitedInstalled(t)
			n.put(filepath.Join(n.stub, "status"), `{"connections":[{"id":"`+connID+`","worker":{"state":"`+state+`"}}],`+job+`}`)
			rep := ProbeNibfinHost(context.Background(), 42).Report(context.Background()).NibfinHost
			if rep == nil || rep.Worker != nfWorker || rep.Link == nil || rep.Link.State != state || len(rep.Jobs) != 1 || rep.Shared == nil || rep.Shared.Total != 2 {
				t.Errorf("report %+v", rep)
			}
		})
	}
	// Any other station keeps the default connection's Worker and link.
	n := newNFFake(t, &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}})
	useSide(t)
	n.installed(t, station, nfImage)
	n.put(filepath.Join(n.stub, "status"), `{"worker":{"state":"connected","since":"2026-01-01T00:00:00Z"}}`)
	rep := ProbeNibfinHost(context.Background(), 42).Report(context.Background()).NibfinHost
	if rep == nil || rep.Worker != nfWorker || rep.Link == nil || rep.Link.State != "connected" || rep.Link.Since == "" {
		t.Errorf("report %+v", rep)
	}
}
