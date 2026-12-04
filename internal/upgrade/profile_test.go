package upgrade

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// With a test profile upgrade never takes the repository path, whose
// workflow files belong to no profile, nor reads the Actions runners.
func TestProfileUpgradeNeverTakesTheRepositoryPath(t *testing.T) {
	t.Setenv(profile.Env, "e2e")
	s := &fakeSide{}
	useSide(t, s)
	p := Params{Repo: "o/r", Resolve: func(string) (string, error) {
		t.Error("repository resolved")
		return "", errors.New("no")
	}}
	_, err := New(p).Plan(context.Background())
	if op.Code(err) != op.CodeWorkerMissing {
		t.Fatalf("nothing set up: %v", err)
	}
	for _, want := range []string{"profile e2e", "Octo", "gh nibfin setup", "gh nibfin runner add"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q lacks %q", err, want)
		}
	}
	for _, code := range []string{op.CodeScopeMissing, op.CodeGitHubAPIFailed} {
		s.recErr = op.Errorf(code, "gists")
		if _, err := New(p).Plan(context.Background()); op.Code(err) != code {
			t.Errorf("%s: %v", code, err)
		}
	}
}

func TestProfileUpgrade(t *testing.T) {
	t.Setenv(profile.Env, "e2e")
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: behindCommit, access: ownerAccess()}
	h := &fakeNibfinHost{worker: "https://w", image: "old", runners: 2}
	s := &fakeSide{setUp: true, host: h, records: []workerRef{w}, at: map[string]*fakeWorker{"https://w": w}}
	useSide(t, s)
	_, p, r, err := runHosted(t, Params{})
	if err != nil {
		t.Fatalf("upgrade: %v %v", err, r)
	}
	if h.runnerReads != 0 || strings.Contains(strings.Join(p.Notes, "\n"), "Actions runners") {
		t.Errorf("Actions runners read %d times: %q", h.runnerReads, p.Notes)
	}
	if !slices.Equal(s.rdNames, []string{"nibfin-upgrade-42-e2e"}) {
		t.Errorf("box %v", s.rdNames)
	}
}
