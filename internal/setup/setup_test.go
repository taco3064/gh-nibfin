package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

func TestSetupNotInstalled(t *testing.T) {
	w := newWorld(t)
	installWait, w.installAfter = 10*time.Second, 2
	p, r, err := w.run(Params{})
	if err != nil {
		t.Fatalf("setup: %v %v", err, r)
	}
	if p.ReadOnly || !p.Confirm || p.Steps[1].ID != "login:nibfin" || p.Steps[1].NoChange || !p.Steps[2].AfterStart {
		t.Errorf("plan %+v", p)
	}
	if !slices.Equal(w.installPages(), []string{"https://github.com/apps/nibfin/installations/new"}) || !w.waited() || w.authorizations != 1 {
		t.Errorf("opened %v, authorizations %d", w.opened, w.authorizations)
	}
	if got := w.kinds("nibfin"); !slices.Equal(got, []string{op.StepOpenURL, op.StepDeviceCode, op.StepSucceeded}) {
		t.Errorf("authorization steps %v", got)
	}
	if got := w.kinds(providerGitHub); !slices.Equal(got, []string{op.StepOpenURL, op.StepSucceeded}) {
		t.Errorf("install steps %v", got)
	}
	for id, c := range items(t, r) {
		if !c.Confirmed {
			t.Errorf("item %s: %+v", id, c)
		}
	}
	if fmt.Sprint(r["account"]) != "Octo (User)" || r["repositories"] != "all" || fmt.Sprint(r["installation"]) != "5, all repositories" || r["pending"] != nil {
		t.Errorf("result %v", r)
	}
}

// An installed App is only reported: nothing is opened and nothing changes.
func TestSetupInstalled(t *testing.T) {
	w := newWorld(t)
	w.installed = true
	if _, _, err := w.run(Params{}); err != nil {
		t.Fatal(err)
	}
	// Without a stored token setup authorizes and changes nothing more.
	if w.authorizations != 1 || len(w.installPages()) != 0 {
		t.Errorf("first run: %d authorizations, opened %v", w.authorizations, w.opened)
	}
	w.opened, w.ia.steps = nil, nil
	p, r, err := w.run(Params{})
	if err != nil || !p.ReadOnly || p.Confirm || len(p.Changes()) != 0 || len(p.Notes) != 0 {
		t.Fatalf("plan %+v %v", p, err)
	}
	if len(w.opened) != 0 || len(w.ia.steps) != 0 || w.authorizations != 1 {
		t.Errorf("opened %v, steps %v", w.opened, w.ia.steps)
	}
	if c := items(t, r)[idInstall]; !c.Confirmed || c.State != stateAll {
		t.Errorf("install %+v", c)
	}
}

func TestSetupSelectedAndPending(t *testing.T) {
	w := newWorld(t)
	w.installed, w.selection, w.pending, w.repos = true, "selected", true, []string{"Octo/a", "Octo/b"}
	_, r, err := w.run(Params{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r)
	for _, want := range []string{
		`"repositories":{"names":["Octo/a","Octo/b"],"complete":true}`,
		`"pending":{"permissions":{"actions":"write"},"events":["push"],"accept_url":"https://github.com/settings/installations/5/permissions/update"}`,
		`"installation":{"id":5,"repository_selection":"selected"}`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("result lacks %s: %s", want, b)
		}
	}
	notes := r[op.ResultNotes].([]string)
	if len(notes) != 1 || !strings.Contains(notes[0], "actions: write, event push") || !strings.Contains(notes[0], "accepts them at https://github.com/settings/installations/5/permissions/update") {
		t.Errorf("notes %q", notes)
	}
	if c := items(t, r)[idInstall]; !c.Confirmed || c.State != stateSelected {
		t.Errorf("install %+v", c)
	}
	if got := fmt.Sprint(r["repositories"], "|", r["pending"]); !strings.HasPrefix(got, "Octo/a, Octo/b|actions: write, event push; accept at https://") {
		t.Errorf("printed %q", got)
	}
	// More repositories than were read.
	w.total = 500
	_, r, err = w.run(Params{})
	if err != nil || r["repositories"].(repositories).Complete || !strings.HasSuffix(fmt.Sprint(r["repositories"]), "(and more)") {
		t.Errorf("incomplete: %v %v", r["repositories"], err)
	}
}

func TestSetupOrganization(t *testing.T) {
	w := newWorld(t)
	w.installed = true
	for _, member := range []map[string]string{nil, {"state": "active", "role": "member"}, {"state": "pending", "role": "admin"}} {
		w.member = member
		if _, _, err := w.run(Params{Org: "acme"}); op.Code(err) != op.CodeNotOrgAdmin {
			t.Errorf("%v: %v", member, err)
		}
	}
	// A refusal comes before anything is opened, requested or stored.
	if len(w.opened) != 0 || len(w.requests) != 0 {
		t.Errorf("opened %v, requests %v", w.opened, w.requests)
	}
	w.member, w.installed, w.installAfter, installWait = map[string]string{"state": "active", "role": "admin"}, false, 1, 10*time.Second
	_, r, err := w.run(Params{Org: "acme"})
	if err != nil || fmt.Sprint(r["account"]) != "acme (Organization)" {
		t.Fatalf("admin: %v %v", r, err)
	}
	if !slices.ContainsFunc(w.requests, func(s string) bool { return strings.Contains(s, "/installed?account=acme ") }) {
		t.Errorf("requests %v", w.requests)
	}
}

// A test profile installs the staging App, reads it back through the staging
// Worker and keeps its own token; the output names no profile option.
func TestSetupProfile(t *testing.T) {
	w := newWorld(t)
	t.Setenv(profile.Env, "e2e")
	installWait, w.installAfter = 10*time.Second, 1
	if _, r, err := w.run(Params{}); err != nil {
		t.Fatalf("%v %v", err, r)
	}
	if !slices.Equal(w.installPages(), []string{"https://github.com/apps/nibfin-staging/installations/new"}) {
		t.Errorf("opened %v", w.opened)
	}
	if !slices.ContainsFunc(w.requests, func(s string) bool {
		return strings.HasPrefix(s, "GET https://nibfin-worker-staging.june-shoal.workers.dev/installed?account=Octo Bearer ghu_")
	}) {
		t.Errorf("requests %v", w.requests)
	}
	dir, _ := appauth.ConfigDir()
	if _, err := os.Stat(filepath.Join(dir, "nibfin", "auth", "42-e2e.json")); err != nil {
		t.Error(err)
	}
}

// A refused token is discarded and the account authorized once more.
func TestSetupRefusedToken(t *testing.T) {
	for _, api := range []bool{false, true} {
		w := newWorld(t)
		w.installed, w.selection, w.repos = true, "selected", []string{"Octo/a"}
		if _, _, err := w.run(Params{}); err != nil {
			t.Fatal(err)
		}
		if api {
			w.refuseAPI = 1
			// A read-back on a terminal may authorize again.
			null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer null.Close()
			if _, _, err := w.run(Params{Terminal: &op.Terminal{Err: null}}); err != nil {
				t.Fatalf("GitHub 401: %v", err)
			}
		} else {
			w.refuseWorker = 1
			p, _, err := w.run(Params{})
			if err != nil || p.Steps[1].NoChange {
				t.Fatalf("Worker 401: %+v %v", p, err)
			}
		}
		if w.authorizations != 2 {
			t.Errorf("api %v: authorizations %d", api, w.authorizations)
		}
	}
	// A Worker that refuses every token ends the run.
	w := newWorld(t)
	w.refuseWorker = 100
	if _, _, err := w.run(Params{}); op.Code(err) != op.CodeWorkerError || w.authorizations != 2 {
		t.Errorf("always refused: %v, authorizations %d", err, w.authorizations)
	}
}

func TestInstallWaitEnds(t *testing.T) {
	w := newWorld(t)
	_, r, err := w.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	c := items(t, r)[idInstall]
	if c.Confirmed || c.State != stateInstallOpened || c.Reason != "not installed: finish at https://github.com/apps/nibfin/installations/new, then run gh nibfin setup again" {
		t.Errorf("install = %+v", c)
	}
	if got := w.kinds(providerGitHub); !slices.Equal(got, []string{op.StepOpenURL, op.StepFailed}) {
		t.Errorf("github steps = %v", got)
	}
	if last := w.ia.steps[len(w.ia.steps)-1]; !strings.Contains(last.Message, "not confirmed") || !strings.Contains(last.Message, "within 30ms") {
		t.Errorf("closing step = %+v", last)
	}
}

// A cancelled request ends the wait as cancelled; a failed read does not end
// it, and is named when the time is up.
func TestInstallWaitCancelAndFailedReads(t *testing.T) {
	w := newWorld(t)
	installWait = 10 * time.Second
	s := New(Params{Interact: w.ia})
	ctx, cancel := context.WithCancel(context.Background())
	p, err := s.Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ctx = op.WithProgress(ctx, func(ev op.Event) {
		if strings.Contains(ev.Message, "waiting for you") {
			cancel()
		}
	})
	if err := s.Apply(ctx, p); op.Code(err) != op.CodeCancelled {
		t.Errorf("cancelled: %v", err)
	}

	w = newWorld(t)
	s = New(Params{Interact: w.ia})
	if p, err = s.Plan(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx = op.WithProgress(context.Background(), func(ev op.Event) {
		if strings.Contains(ev.Message, "waiting for you") {
			w.workerDown = true
		}
	})
	// The Worker client retries with a pause of its own, so fail fast.
	if err := s.Apply(ctx, p); err != nil {
		t.Fatalf("failed reads: %v", err)
	}
	w.workerDown = false
	r, err := s.ReadBack(context.Background(), p)
	if notes := r[op.ResultNotes].([]string); err != nil || len(notes) != 1 || !strings.Contains(notes[0], "the last read failed") {
		t.Errorf("%v %v", notes, err)
	}
}

// A gh account or organization that cannot be read ends setup before anything
// is opened, requested or stored.
func TestSetupOwnerRefusals(t *testing.T) {
	const membership = "user/memberships/orgs/acme"
	invalid := map[string]any{"login": "not a login", "id": 0}
	for _, c := range []struct {
		name, org, code, text string
		status                map[string]int
		body                  map[string]any
	}{
		{name: "user read fails", code: op.CodeGitHubAPIFailed, text: "read the gh account", status: map[string]int{"user": 500}},
		{name: "invalid user", code: op.CodeGitHubAPIFailed, text: "not a valid login", body: map[string]any{"user": invalid}},
		{name: "no organization", org: "acme", code: op.CodeNotFound, text: "acme was not found", status: map[string]int{"orgs/acme": 404}},
		{name: "organization read fails", org: "acme", code: op.CodeGitHubAPIFailed, text: "read the organization acme", status: map[string]int{"orgs/acme": 500}},
		{name: "no read:org", org: "acme", code: op.CodeScopeMissing, text: "gh auth refresh -s read:org", status: map[string]int{membership: 403}},
		{name: "membership read fails", org: "acme", code: op.CodeGitHubAPIFailed, text: "read your membership of acme", status: map[string]int{membership: 500}},
		{name: "invalid organization", org: "acme", code: op.CodeGitHubAPIFailed, text: "not a valid login", body: map[string]any{"orgs/acme": invalid}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.member = map[string]string{"state": "active", "role": "admin"}
			w.ghStatus, w.ghBody = c.status, c.body
			_, _, err := w.run(Params{Org: c.org})
			if op.Code(err) != c.code || !strings.Contains(err.Error(), c.text) {
				t.Errorf("%v", err)
			}
			if len(w.opened) != 0 || len(w.requests) != 0 {
				t.Errorf("opened %v, requests %v", w.opened, w.requests)
			}
		})
	}
}

func TestSetupPlanFailures(t *testing.T) {
	if _, err := New(Params{}).Plan(context.Background()); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("no terminal: %v", err)
	}
	w := newWorld(t)
	for org, code := range map[string]string{"bad org!": op.CodeInvalidArgument} {
		if _, _, err := w.run(Params{Org: org}); op.Code(err) != code {
			t.Errorf("%s: %v", org, err)
		}
	}
	if err := New(Params{Interact: w.ia}).Apply(context.Background(), op.Plan{}); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("apply without plan: %v", err)
	}
}

func TestWaitText(t *testing.T) {
	for d, want := range map[time.Duration]string{time.Minute: "1 minute", 15 * time.Minute: "15 minutes", time.Second: "1s"} {
		if got := waitText(d); got != want {
			t.Errorf("%v = %q", d, got)
		}
	}
}
