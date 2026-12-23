package op

import (
	"testing"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// A station saved with either production Worker URL is registered with the
// production Worker, so none of its connections is stale.
func TestStationSavedWithEitherProductionURLIsNotStale(t *testing.T) {
	s := useSide(t)
	s.url = "https://mcp.nibfin.com"
	for _, saved := range []string{"https://nibfin-worker.tabacotaco.workers.dev", "https://mcp.nibfin.com"} {
		set, err := runners.ParseSettings([]byte(`{"worker":"` + saved + `","installation":10,"user":42,"connections":[` +
			`{"id":"own","kind":"own","worker":"` + saved + `","installation":11,"user":42},` +
			`{"id":"host","worker":"` + saved + `","installation":12,"user":7}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if stale, err := staleSettings(set); err != nil || stale {
			t.Errorf("%s: staleSettings = %v, %v", saved, stale, err)
		}
		revs, err := revocations(set)
		if err != nil || len(revs) != 3 {
			t.Fatalf("%s: revocations %v, %v", saved, revs, err)
		}
		for _, v := range revs {
			if v.stale {
				t.Errorf("%s: %s is marked stale", saved, v.stepID())
			}
		}
		if got := set.Worker; got != saved {
			t.Errorf("saved worker changed to %q", got)
		}
	}
	set, _ := runners.ParseSettings([]byte(`{"worker":"https://nibfin-7.octo.workers.dev","installation":10,"user":42}`))
	if stale, _ := staleSettings(set); !stale {
		t.Error("a self-hosted Worker is no longer reported as unused")
	}
}
