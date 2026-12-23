package op

import (
	"context"
	"path/filepath"
	"strings"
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

// stationSaved is an installed station whose settings save the given Worker
// URL for its default connection and a named own connection.
func stationSaved(saved string) string {
	return `{"worker":"` + saved + `","installation":10,"user":42,"name":"box","image":"` + nfImage +
		`","providers":{"claude":{"slots":2,"model":"opus"}},"connections":[` +
		`{"id":"own-88","kind":"own","worker":"` + saved + `","installation":88,"user":42,"slotLimit":1}]}`
}

// Each station command treats a station saved with either production URL as
// registered with the current Worker, and leaves the saved URL as it was.
func TestStationCommandsAcceptEitherProductionURL(t *testing.T) {
	ctx := context.Background()
	for _, saved := range []string{"https://nibfin-worker.tabacotaco.workers.dev", "https://mcp.nibfin.com"} {
		t.Run(saved, func(t *testing.T) {
			n := newNFFake(t, &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}})
			side := useSide(t)
			side.url = "https://mcp.nibfin.com"
			settings := stationSaved(saved)
			n.installed(t, settings, nfImage)
			n.put(filepath.Join(n.stub, "status"), `{}`)
			n.put(filepath.Join(n.hostDir(), "host-keys", "own-88"), "ck-1\n")

			// Status: reading the host keys does not report another Worker.
			p := ProbeNibfinHost(ctx, nfUser)
			if p.State != HostPresent {
				t.Fatalf("probe = %+v", p)
			}
			if keys, err := p.Keys(ctx); err != nil || len(keys) != 2 {
				t.Errorf("status keys = %+v, %v", keys, err)
			}
			if rep := p.Report(ctx).NibfinHost; rep == nil || rep.Error != nil || rep.Worker != saved {
				t.Errorf("status report = %+v", rep)
			}

			// Upgrade: not stale, and the plan is made.
			u, found, err := FindNibfinHost(ctx, nfUser)
			if err != nil || !found {
				t.Fatalf("find: %v %v", found, err)
			}
			if stale, err := u.Stale(); err != nil || stale {
				t.Errorf("upgrade stale = %v, %v", stale, err)
			}
			if _, err := u.Plan(ctx, nfImage); err != nil {
				t.Errorf("upgrade plan: %v", err)
			}

			// Add: no migration, the key is kept and nothing changes.
			plan, err := StationAdd(StationAddParams{Provider: "claude", Jobs: "2"}).Plan(ctx)
			if err != nil {
				t.Fatalf("add plan: %v", err)
			}
			if k, ok := findID(plan.Steps, idHostKey); !ok || !k.NoChange {
				t.Errorf("add re-registers the host key: %+v", k)
			}
			for _, s := range plan.Steps {
				if strings.Contains(s.Action+s.Detail, "migrat") || strings.Contains(s.Current, "no longer") {
					t.Errorf("add migrates: %+v", s)
				}
			}
			if _, r, err := Run(ctx, StationAdd(StationAddParams{Provider: "claude", Jobs: "2"}), &yes{}); err != nil {
				t.Fatalf("add: %v\n%+v", err, r)
			} else {
				confirmedAll(t, r)
			}
			if got := n.settings(t); got.Worker != saved {
				t.Errorf("add rewrote worker to %q", got.Worker)
			}

			// Connect: the installation the default serves is already served.
			if _, err := connectCode("10." + regCode).Plan(ctx); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "already serves") {
				t.Errorf("connect default installation: %v", err)
			}
			if _, err := connectCode("88." + regCode).Plan(ctx); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "already serves") {
				t.Errorf("connect own installation: %v", err)
			}
			if _, err := connectCode(fullCode).Plan(ctx); err != nil {
				t.Errorf("connect a new installation: %v", err)
			}
		})
	}
}
