package setup

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// A test profile has its own App, Worker, gist record and nibfin-host beside
// the ones of the account without a profile; NIBFIN_PROFILE selects it and
// the two sets never read or write each other.

func TestProfileNamesStayWithinTheProvidersLimits(t *testing.T) {
	longest := owner{Login: strings.Repeat("a", 39), ID: 9223372036854775807, Type: typeUser}
	short := owner{Login: "Octo", ID: userID, Type: typeUser}
	for _, tc := range []struct {
		profile, app, slug, worker, gist, file string
	}{
		{"", "Nibfin Octo", "nibfin-octo", "nibfin-42", "Nibfin Worker record (gh nibfin setup; no secrets)", "nibfin-worker-42.json"},
		{"e2e", "Nibfin Octo e2e", "nibfin-octo-e2e", "nibfin-42-e2e", "Nibfin Worker record e2e (gh nibfin setup; no secrets)", "nibfin-worker-42-e2e.json"},
	} {
		t.Setenv(profile.Env, tc.profile)
		if short.appName() != tc.app || short.defaultSlug() != tc.slug || short.workerName() != tc.worker || recordDescription() != tc.gist || recordFile(short.ID) != tc.file {
			t.Errorf("%q: %q %q %q %q %q", tc.profile, short.appName(), short.defaultSlug(), short.workerName(), recordDescription(), recordFile(short.ID))
		}
	}
	t.Setenv(profile.Env, "abcdefg")
	if n := longest.appName(); n != "Nibfin 9223372036854775807 abcdefg" || len(n) > maxAppName || !slugPattern.MatchString(longest.defaultSlug()) {
		t.Errorf("long login: %q (%d)", n, len(n))
	}
	if n := longest.workerName(); len(n) > 63 || strings.HasSuffix(n, "-") {
		t.Errorf("Worker %q", n)
	}
	// The longest login that still fits keeps the login.
	fits := owner{Login: strings.Repeat("b", 34-len("Nibfin  abcdefg")), ID: 5}
	if fits.appName() != "Nibfin "+fits.Login+" abcdefg" {
		t.Errorf("fitting login: %q", fits.appName())
	}
	fits.Login += "b"
	if fits.appName() != "Nibfin 5 abcdefg" {
		t.Errorf("one over: %q", fits.appName())
	}
}

func TestWorkerURLsOfTheOtherSetAreRefused(t *testing.T) {
	o := owner{Login: "Octo", ID: userID, Type: typeUser}
	plain := "https://nibfin-42.octo.workers.dev"
	e2e := "https://nibfin-42-e2e.octo.workers.dev"
	other := "https://nibfin-42-qa.octo.workers.dev"
	for _, tc := range []struct {
		profile string
		ok      string
		refused []string
	}{
		{"", plain, []string{e2e, other}},
		{"e2e", e2e, []string{plain, other, "https://nibfin-42-e2ex.octo.workers.dev", "https://nibfin-42-e2e-x.octo.workers.dev"}},
	} {
		t.Setenv(profile.Env, tc.profile)
		if id, ok := workerOwnerOf(tc.ok); !ok || id != userID || !isWorkerURL(tc.ok, o) || newRecord(o, tc.ok, recordApp{ClientID: "x"}).check(o) != nil {
			t.Errorf("%q refuses its own %s", tc.profile, tc.ok)
		}
		for _, raw := range tc.refused {
			if _, ok := workerOwnerOf(raw); ok || isWorkerURL(raw, o) || newRecord(o, raw, recordApp{ClientID: "x"}).check(o) == nil {
				t.Errorf("%q accepts %s", tc.profile, raw)
			}
		}
	}
}

// No token goes to a Worker of the other set, whether the URL comes from
// --worker or from this host's settings.
func TestProfileSendsNoTokenToTheOtherSet(t *testing.T) {
	ctx := context.Background()
	newEnv(t).installed()
	ghToken = func() (string, error) { t.Error("token read"); return ghTok, nil }
	for _, tc := range []struct{ profile, url, form string }{
		{"e2e", "https://nibfin-77.acme.workers.dev", "https://nibfin-<organization id>-e2e.<subdomain>.workers.dev"},
		{"", "https://nibfin-77-e2e.acme.workers.dev", "https://nibfin-<organization id>.<subdomain>.workers.dev"},
	} {
		t.Setenv(profile.Env, tc.profile)
		_, err := HostSide{}.Worker(ctx, op.WorkerQuery{Org: "acme", URL: tc.url})
		if op.Code(err) != op.CodeInvalidArgument || !strings.Contains(err.Error(), tc.form) {
			t.Errorf("--worker %s: %v", tc.url, err)
		}
		if _, err := WorkerAt(ctx, nil, tc.url); op.Code(err) != op.CodeWorkerMissing {
			t.Errorf("WorkerAt(%s): %v", tc.url, err)
		}
	}
	ghToken = func() (string, error) { return ghTok, nil }
	t.Setenv(profile.Env, "e2e")
	if _, err := (HostSide{}).Worker(ctx, op.WorkerQuery{Saved: "https://nibfin-42.octo.workers.dev"}); op.Code(err) != op.CodeWorkerMissing {
		t.Errorf("saved: %v", err)
	}
}

func TestSetupWithAProfileMakesASecondSet(t *testing.T) {
	e := newEnv(t)
	e.installed()
	first := e.gh.gists[0]
	files := maps.Clone(first.files)

	t.Setenv(profile.Env, "e2e")
	// The profile's own account state: nothing yet, the shared subdomain.
	e.cf.exists, e.cf.vars, e.cf.secrets = false, map[string]string{}, map[string]string{}
	*e.app = fakeApp{ownerID: userID, hookSecret: testHookSec}
	e.wk.installAs = "all"
	installWait = installPoll * 5000
	e.cf.paths, e.gh.calls, e.gh.gistWrites = nil, nil, nil

	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if e.manifests[0].Name != "Nibfin Octo e2e" || e.cf.vars[varSlug] != "nibfin-octo-e2e" {
		t.Errorf("App %q, vars %v", e.manifests[0].Name, e.cf.vars)
	}
	for _, p := range e.cf.paths {
		if strings.Contains(p, "/workers/scripts/") && !strings.Contains(p, "/workers/scripts/nibfin-42-e2e/") {
			t.Errorf("Cloudflare %s", p)
		}
	}
	for _, d := range e.deploys() {
		if !slices.Contains(d.argv, "nibfin-42-e2e") || slices.Contains(d.argv, "nibfin-42") {
			t.Errorf("deploy %q", d.argv)
		}
	}
	for _, c := range e.gh.calls {
		if c == "GET apps/nibfin-octo" || strings.HasSuffix(c, "gists/rec1") {
			t.Errorf("the first set was asked for: %s", c)
		}
	}
	if !maps.Equal(first.files, files) {
		t.Errorf("first record changed: %v", first.files)
	}
	g := e.gh.recordGists()
	if len(e.gh.gists) != 2 || len(g) != 1 || g[0] == first || len(g[0].files) != 1 || g[0].files["nibfin-worker-42-e2e.json"] == "" {
		t.Fatalf("gists %+v", e.gh.gists)
	}
	for _, n := range r[op.ResultNotes].([]string) {
		if strings.Contains(n, first.id) {
			t.Errorf("note names the other record: %s", n)
		}
	}

	// A run again changes nothing in either set.
	e.gh.gistWrites = nil
	if _, _, err := e.run(Params{}); err != nil || len(e.gh.gistWrites) != 0 || len(e.gh.gists) != 2 {
		t.Errorf("again: %v, writes %q", err, e.gh.gistWrites)
	}

	// Each set's lookups see only their own record, with several record
	// gists of each.
	e.gh.gists = append(e.gh.gists, &fakeGist{id: "rec9", desc: recordDescription(), ownerID: userID, created: "2027-01-01T00:00:00Z", files: map[string]string{}})
	for _, tc := range []struct{ profile, gist, otherGist string }{{"e2e", g[0].id, "rec1"}, {"", "rec1", g[0].id}} {
		t.Setenv(profile.Env, tc.profile)
		found, err := findRecordGist(context.Background(), e.gh, userID)
		if err != nil || found.ID != tc.gist {
			t.Errorf("%q: %+v %v", tc.profile, found, err)
			continue
		}
		for _, u := range found.others {
			if strings.HasSuffix(u, "/"+tc.otherGist) {
				t.Errorf("%q names the other set's gist %s", tc.profile, u)
			}
		}
	}
	// A file of the other set in a gist is not read.
	t.Setenv(profile.Env, "")
	first.files["nibfin-worker-42-e2e.json"] = "{"
	list, err := ListRecords(context.Background(), e.gh)
	if err != nil || len(list.Workers) != 1 || len(list.Invalid) != 0 {
		t.Errorf("without a profile: %+v %v", list, err)
	}
}

func TestProfileSetupAccountAndNames(t *testing.T) {
	e := newEnv(t)
	e.installed()
	t.Setenv(profile.Env, "e2e")
	c, err := HostSide{}.Caller(context.Background())
	if err != nil || c.SetupAccount || c.AppName != "Nibfin Octo e2e" {
		t.Errorf("Caller = %+v, %v", c, err)
	}
	if last := e.gh.calls[len(e.gh.calls)-1]; last != "GET apps/nibfin-octo-e2e" {
		t.Errorf("asked %s", last)
	}
}
