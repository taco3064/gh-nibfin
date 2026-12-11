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
	n := newNFFake(t, &fakeHost{volumes: map[string]bool{"claude": true, "codex": true}, loggedIn: map[string]bool{"claude": true, "codex": true}})
	side := useSide(t)
	return n, side
}

func addWithCode(provider string) Operation {
	return StationAdd(StationAddParams{Provider: provider, Jobs: DefaultRunnerAddCount, Code: fullCode})
}

const station = `{"worker":"` + nfWorker + `","installation":10,"user":42,"name":"box","image":"` + nfImage + `","providers":{"claude":{"slots":3}}}`

func jobsOf(t *testing.T, n *nfFake) (claude, codex int, hosting bool) {
	t.Helper()
	s := n.settings(t)
	return s.Slots("claude"), s.Slots("codex"), strings.Contains(n.read(t, filepath.Join(n.hostDir(), "settings.json")), connID)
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
	if claude, _, hosting := jobsOf(t, n); claude != 2 || !hosting {
		t.Errorf("claude %d, hosting %v", claude, hosting)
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
	if claude, _, hosting := jobsOf(t, n); claude != 2 || !hosting || !strings.Contains(n.read(t, n.unitFile()), "WantedBy=default.target") {
		t.Errorf("claude %d, hosting %v, unit %s", claude, hosting, n.read(t, n.unitFile()))
	}
}

func TestAddWithCodeAddsAMissingProvider(t *testing.T) {
	n, _ := codeFixture(t)
	n.installed(t, station, nfImage)
	_, r, err := Run(context.Background(), addWithCode("codex"), &yes{})
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	confirmedAll(t, r)
	if claude, codex, hosting := jobsOf(t, n); claude != 3 || codex != 2 || !hosting {
		t.Errorf("claude %d, codex %d, hosting %v", claude, codex, hosting)
	}
}

func TestAddWithCodeKeepsAProvidersJobs(t *testing.T) {
	ctx := context.Background()
	n, side := codeFixture(t)
	n.installed(t, station, nfImage)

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
		if !strings.Contains(strings.Join(p.Notes, "\n"), "claude keeps its 3 jobs") {
			t.Errorf("notes %v", p.Notes)
		}
		if claude, _, hosting := jobsOf(t, n); claude != 3 || hosting {
			t.Errorf("claude %d, hosting %v", claude, hosting)
		}
	}

	side.regErr = nil
	_, r, err := Run(ctx, addWithCode("claude"), &yes{})
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	confirmedAll(t, r)
	if claude, _, hosting := jobsOf(t, n); claude != 3 || !hosting {
		t.Errorf("claude %d, hosting %v", claude, hosting)
	}
}

// A provider at the most jobs nibfin-host runs still takes a code: the code
// form adds none.
func TestAddWithCodeAtTheJobLimit(t *testing.T) {
	n, _ := codeFixture(t)
	n.installed(t, strings.Replace(station, `"slots":3`, `"slots":63`, 1), nfImage)
	_, r, err := Run(context.Background(), addWithCode("claude"), &yes{})
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	confirmedAll(t, r)
	if claude, _, hosting := jobsOf(t, n); claude != 63 || !hosting {
		t.Errorf("claude %d, hosting %v", claude, hosting)
	}
}
