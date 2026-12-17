package op

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// codeFixture is a host with both providers logged in.
func codeFixture(t *testing.T) (*nfFake, *fakeSide) {
	t.Helper()
	n := newNFFake(t, &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}})
	side := useSide(t)
	return n, side
}

func addWithCode(provider string) Operation {
	return StationAdd(StationAddParams{Provider: provider, Code: fullCode})
}

const station = `{"worker":"` + nfWorker + `","installation":10,"user":42,"name":"box","image":"` + nfImage + `","providers":{"claude":{"slots":3}}}`

// jobsOf is the station's count, its providers and whether it has the hosting
// connection.
func jobsOf(t *testing.T, n *nfFake) (count int, providers string, hosting bool) {
	t.Helper()
	s := n.settings(t)
	return s.Count(), strings.Join(s.ProviderNames(), ","), strings.Contains(n.read(t, filepath.Join(n.hostDir(), "settings.json")), connID)
}

func TestAddWithCodeInstallsTheStation(t *testing.T) {
	n, side := codeFixture(t)
	side.valid = map[int64]string{}
	p, r, err := Run(context.Background(), addWithCode("claude"), &yes{})
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	confirmedAll(t, r)
	noSecret(t, "plan", p)
	noSecret(t, "result", r)
	if s, ok := findID(p.Steps, idConnection); !ok || !s.AfterStart {
		t.Errorf("connection item %+v", p.Steps)
	}
	if count, p, hosting := jobsOf(t, n); count != 4 || p != "claude" || !hosting {
		t.Errorf("%d jobs of %s, hosting %v", count, p, hosting)
	}
	if !strings.Contains(n.read(t, n.unitFile()), "WantedBy=default.target") || !strings.Contains(n.log(t, "systemctl.log"), "--user restart nibfin-host-42.service") && !strings.Contains(n.log(t, "systemctl.log"), "--user start nibfin-host-42.service") {
		t.Errorf("not started at boot:\n%s", n.log(t, "systemctl.log"))
	}
}

// A station with no registration of its own is started only by the code's
// connection.
func TestAddWithCodeWithoutRepositories(t *testing.T) {
	n, side := codeFixture(t)
	side.valid, side.installations = map[int64]string{}, nil
	p, r, err := Run(context.Background(), addWithCode("claude"), &yes{})
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	confirmedAll(t, r)
	if s, ok := findID(p.Steps, idService); ok {
		t.Errorf("the add plans the service: %+v", s)
	}
	for _, note := range r[ResultNotes].([]string) {
		if note == connectsOnInit {
			t.Errorf("notes %v", r[ResultNotes])
		}
	}
	if count, _, hosting := jobsOf(t, n); count != 4 || !hosting || !strings.Contains(n.read(t, n.unitFile()), "WantedBy=default.target") {
		t.Errorf("%d jobs, hosting %v, unit %s", count, hosting, n.read(t, n.unitFile()))
	}
}

func TestAddWithCodeAddsAMissingProvider(t *testing.T) {
	n, _ := codeFixture(t)
	n.installed(t, strings.Replace(station, `"claude":{"slots":3}`, `"scripted":{"slots":1}`, 1), nfImage)
	_, r, err := Run(context.Background(), addWithCode("claude"), &yes{})
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	confirmedAll(t, r)
	if count, p, hosting := jobsOf(t, n); p != "scripted,claude" || !hosting {
		t.Errorf("%d jobs of %s, hosting %v", count, p, hosting)
	}
}

func TestAddWithCodeKeepsAProvidersJobs(t *testing.T) {
	ctx := context.Background()
	n, side := codeFixture(t)
	n.installed(t, station, nfImage)
	// The station is aligned first, so the code form has nothing to add.
	if _, _, err := Run(ctx, StationAdd(StationAddParams{Provider: "claude"}), &yes{}); err != nil {
		t.Fatal(err)
	}

	// The code is refused after the add: no job was added, and a redo adds
	// none either.
	side.regErr = Errorf(CodeWorkerError, "HOST_CODE_INVALID")
	for range 2 {
		p, _, err := Run(ctx, addWithCode("claude"), &yes{})
		if Code(err) != CodeWorkerError {
			t.Fatalf("refused code: %v", err)
		}
		if s, _ := findID(p.Steps, idSettings); !s.NoChange {
			t.Errorf("jobs item %+v", s)
		}
		if count, _, hosting := jobsOf(t, n); count != 3 || hosting {
			t.Errorf("%d jobs, hosting %v", count, hosting)
		}
	}

	side.regErr = nil
	_, r, err := Run(ctx, addWithCode("claude"), &yes{})
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	confirmedAll(t, r)
	if count, _, hosting := jobsOf(t, n); count != 3 || !hosting {
		t.Errorf("%d jobs, hosting %v", count, hosting)
	}
}
