package setup

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// leaks fails when any credential appears in what setup showed or ran.
func (e *env) leaks(r op.Result, err error) {
	e.t.Helper()
	var shown []string
	b, _ := json.Marshal(r)
	shown = append(shown, string(b))
	if err != nil {
		shown = append(shown, err.Error())
	}
	sb, _ := json.Marshal(e.ia.steps)
	eb, _ := json.Marshal(e.events)
	shown = append(shown, string(sb), string(eb), strings.Join(e.opened, " "))
	for _, c := range e.box.cmds {
		shown = append(shown, strings.Join(c.argv, " "), strings.Join(c.env, " "))
	}
	for _, a := range e.host.calls {
		shown = append(shown, strings.Join(a, " "))
	}
	// The gist never holds a credential either.
	shown = append(shown, e.gh.gistWrites...)
	for _, g := range e.gh.gists {
		for _, c := range g.files {
			shown = append(shown, c)
		}
	}
	all := strings.Join(shown, "\n")
	for _, secret := range []string{"PEMKEY", testHookSec, cfTok, ghTok, "worker-secret"} {
		if strings.Contains(all, secret) {
			e.t.Errorf("%q appears in output, arguments or steps", secret)
		}
	}
}

func TestFirstRunCreatesEverything(t *testing.T) {
	e := newEnv(t)
	e.app.hookSecret = testHookSec
	// The person installs on All repositories while setup waits.
	installWait = 10 * time.Second
	e.wk.installAs, e.wk.installAfter = "all", 2
	before := -1
	e.github = func(e *env, start string) {
		before = len(e.deploys())
		createOnGitHub(e, start)
	}
	plan, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !plan.Confirm || plan.ReadOnly || len(plan.Steps) != 10 {
		t.Errorf("plan = %+v", plan)
	}
	if e.cf.subdomain != "octo" || e.cf.puts[0] != "octo" {
		t.Errorf("subdomain %q, puts %v", e.cf.subdomain, e.cf.puts)
	}
	m := e.manifests[0]
	if m.Name != "Nibfin Octo" || !m.Public || m.HookAttributes.URL != e.workerSrv.URL+"/webhook" || !m.HookAttributes.Active ||
		m.DefaultPermissions["workflows"] != "write" || m.DefaultPermissions["administration"] != "read" ||
		m.DefaultPermissions["actions"] != "write" || m.DefaultPermissions["statuses"] != "write" ||
		!slices.Contains(m.DefaultEvents, "issue_dependencies") || !strings.HasPrefix(m.RedirectURL, "http://localhost:") {
		t.Errorf("manifest = %+v", m)
	}
	if !strings.HasPrefix(e.actions[0], "https://github.com/settings/apps/new?state=") {
		t.Errorf("form action %q", e.actions[0])
	}
	if e.cf.secrets[secretKey] != testPEM || e.cf.secrets[secretWebhook] != testHookSec {
		t.Errorf("secrets = %v", e.cf.secrets)
	}
	want := map[string]string{varOwner: "Octo", varOwnerID: "42", varOwnerType: typeUser, varClientID: "Iv23new", varSlug: "nibfin-octo"}
	for k, v := range want {
		if e.cf.vars[k] != v {
			t.Errorf("var %s = %q, want %q", k, e.cf.vars[k], v)
		}
	}
	d := e.deploys()
	// The Worker code is deployed before the create page opens, without
	// App vars or secrets; the App's vars and secrets come after.
	if len(d) != 2 || before != 1 || d[0].argv[4] != "keep" || d[0].stdin != nil || slices.ContainsFunc(d[0].argv, func(a string) bool { return strings.HasPrefix(a, varClientID+":") }) ||
		d[1].argv[4] != "secrets" || !slices.Contains(d[1].argv, "--no-bundle") || !slices.Contains(d[1].env, accountEnv+"="+testAccount) {
		t.Errorf("deploys before the create page %d, deploys = %+v", before, d)
	}
	defaultCodeUpdate(t, d)
	if e.wk.syncs != 0 {
		t.Errorf("a new App was synced %d times", e.wk.syncs)
	}
	if len(e.opened) != 2 || e.opened[1] != "https://github.com/apps/nibfin-octo/installations/new" {
		t.Errorf("opened = %v", e.opened)
	}
	got := items(t, r)
	for id, state := range map[string]string{idApp: stateCreated, idWorker: stateCreated, idSecrets: stateCreated, idHook: stateCreated, idLogin: stateSignedIn, idSubdomain: stateCreated} {
		if c := got[id]; !c.Confirmed || c.State != state {
			t.Errorf("%s = %+v, want confirmed %q", id, c, state)
		}
	}
	if c := got[idInstall]; !c.Confirmed || c.State != "installed on all repositories" {
		t.Errorf("install = %+v", c)
	}
	if c := got[idRecord]; !c.Confirmed {
		t.Errorf("record = %+v", c)
	}
	if r["workerUrl"] != e.workerSrv.URL {
		t.Errorf("workerUrl = %v", r["workerUrl"])
	}
	if app := r["app"].(map[string]any); app["slug"] != "nibfin-octo" || app["clientId"] != "Iv23new" {
		t.Errorf("app = %v", app)
	}
	if e.box.removed != 1 {
		t.Errorf("container removed %d times", e.box.removed)
	}
	for _, s := range e.wk.auth {
		if s != "Bearer "+ghTok {
			t.Errorf("worker auth %q", s)
		}
	}
	for _, s := range e.cf.auth {
		if s != "Bearer "+cfTok {
			t.Errorf("cloudflare auth %q", s)
		}
	}
	kinds := []string{}
	for _, s := range e.ia.steps {
		kinds = append(kinds, s.Provider+":"+s.Kind)
	}
	wantKinds := []string{"cloudflare:open_url", "cloudflare:device_code", "cloudflare:succeeded", "github:open_url", "github:succeeded", "github:open_url", "github:succeeded"}
	if !slices.Equal(kinds, wantKinds) {
		t.Errorf("steps = %v", kinds)
	}
	if e.ia.steps[1].Code != "a9aaAaAa" || !strings.HasPrefix(e.ia.steps[0].URL, "https://dash.cloudflare.com/") {
		t.Errorf("cloudflare steps = %+v", e.ia.steps[:2])
	}
	e.leaks(r, err)
}

func TestSecondRunChangesNothing(t *testing.T) {
	e := newEnv(t)
	e.installed()
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got := items(t, r)
	for _, id := range []string{idSubdomain, idWorker, idApp, idSecrets, idHook, idInstall} {
		if c := got[id]; !c.Confirmed || c.State != stateNoChange {
			t.Errorf("%s = %+v", id, c)
		}
	}
	if c := got[idLogin]; !c.Confirmed || c.State != stateSignedIn {
		t.Errorf("login = %+v", c)
	}
	if len(e.deploys()) != 0 || e.wk.syncs != 0 || len(e.opened) != 0 || len(e.cf.puts) != 0 {
		t.Errorf("deploys %d, syncs %d, opened %v, puts %v", len(e.deploys()), e.wk.syncs, e.opened, e.cf.puts)
	}
	if app := r["app"].(map[string]any); app["slug"] != "nibfin-octo" || app["url"] != "https://github.com/settings/apps/nibfin-octo" {
		t.Errorf("app = %v", app)
	}
	e.leaks(r, err)
}

func TestHiddenSecretIsRewrittenWithoutAChange(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.app.hidden = true
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if e.wk.syncs != 1 {
		t.Errorf("syncs = %d", e.wk.syncs)
	}
	if c := items(t, r)[idHook]; !c.Confirmed || !strings.HasPrefix(c.State, stateNoChange) || !strings.Contains(c.State, "not readable") {
		t.Errorf("hook = %+v", c)
	}
}

func TestWebhookOutOfSyncIsFixedByTheWorker(t *testing.T) {
	for name, change := range map[string]func(*fakeApp){
		"url":      func(a *fakeApp) { a.hookURL = "https://example.com/hook" },
		"mismatch": func(a *fakeApp) { a.hookSecret = "changed by hand" },
		"absent":   func(a *fakeApp) { a.hookSecret = "" },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.installed()
			change(e.app)
			_, r, err := e.run(Params{})
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			got := items(t, r)
			if e.wk.syncs != 1 || !got[idHook].Confirmed || got[idHook].State != stateUpdated {
				t.Errorf("syncs %d, hook %+v", e.wk.syncs, got[idHook])
			}
			for _, id := range []string{idWorker, idApp, idSecrets, idInstall} {
				if got[id].State != stateNoChange {
					t.Errorf("%s = %+v", id, got[id])
				}
			}
		})
	}
}

func TestMissingWebhookSecretIsWrittenAndSynced(t *testing.T) {
	e := newEnv(t)
	e.installed()
	delete(e.cf.secrets, secretWebhook)
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got := items(t, r)
	if got[idSecrets].State != stateUpdated || got[idHook].State != stateUpdated || e.wk.syncs != 1 {
		t.Errorf("secrets %+v, hook %+v, syncs %d", got[idSecrets], got[idHook], e.wk.syncs)
	}
	if s := e.cf.secrets[secretWebhook]; len(s) != 64 || e.app.hookSecret != s {
		t.Errorf("webhook secret %q, App %q", s, e.app.hookSecret)
	}
	for i, c := range e.box.cmds {
		if c.argv[0] == "wrangler" && c.argv[1] == "secret" && e.box.stdins[i] == "" {
			t.Errorf("secret put without stdin: %v", c.argv)
		}
	}
	e.leaks(r, err)
}

func TestTakenSubdomainTriesTheNext(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.cf.subdomain = ""
	e.cf.taken = map[string]bool{"octo": true}
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !slices.Equal(e.cf.puts, []string{"octo", "octo-nibfin"}) || items(t, r)[idSubdomain].State != stateCreated {
		t.Errorf("puts %v, item %+v", e.cf.puts, items(t, r)[idSubdomain])
	}

	e = newEnv(t)
	e.cf.takeAll = true
	_, _, err = e.run(Params{})
	if op.Code(err) != op.CodeCloudflareAPIFailed || !strings.Contains(err.Error(), "taken") {
		t.Errorf("all taken: %v", err)
	}
}

// defaultCodeUpdate checks that setup's deploys leave Cloudflare's Durable
// Object code update mode alone; only upgrade's redeploy sets it.
func defaultCodeUpdate(t *testing.T, deploys []command) {
	t.Helper()
	for _, c := range deploys {
		if slices.ContainsFunc(c.argv, func(a string) bool { return strings.HasPrefix(a, "--durable-objects-code-update-mode") }) {
			t.Errorf("setup deploy argv %v", c.argv)
		}
	}
}

func TestStaleOwnerVarsRedeployKeepingSecrets(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.cf.vars[varOwner] = "OldName"
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	d := e.deploys()
	if len(d) != 1 || d[0].argv[4] != "keep" || d[0].stdin != nil || e.cf.vars[varOwner] != "Octo" || e.cf.vars[varSlug] != "nibfin-octo" {
		t.Errorf("deploys %+v, vars %v", d, e.cf.vars)
	}
	defaultCodeUpdate(t, d)
	if c := items(t, r)[idWorker]; !c.Confirmed || c.State != stateUpdated {
		t.Errorf("worker = %+v", c)
	}
}

func TestMissingWorkerWithExistingAppIsKeyLost(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.cf.exists, e.cf.vars, e.cf.secrets = false, map[string]string{}, map[string]string{}
	_, _, err := e.run(Params{})
	if op.Code(err) != op.CodeAppKeyLost || !strings.Contains(err.Error(), "https://github.com/settings/apps/nibfin-octo") || !strings.Contains(err.Error(), "gh nibfin setup again") {
		t.Fatalf("err = %v", err)
	}
	if len(e.deploys()) != 0 || len(e.opened) != 0 || e.box.removed != 1 {
		t.Errorf("deploys %d, opened %v, removed %d", len(e.deploys()), e.opened, e.box.removed)
	}
}

func TestMissingWorkerWithoutAppCreates(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.cf.exists, e.cf.vars, e.cf.secrets = false, map[string]string{}, map[string]string{}
	e.app.ownerID = 999 // another owner's App under that slug
	e.app.hookSecret = testHookSec
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(e.deploys()) != 2 || items(t, r)[idApp].State != stateCreated || items(t, r)[idWorker].State != stateCreated {
		t.Errorf("deploys %d, app %+v", len(e.deploys()), items(t, r)[idApp])
	}
}

func TestLostKeyWithVerifiedAppStops(t *testing.T) {
	e := newEnv(t)
	e.installed()
	delete(e.cf.secrets, secretKey)
	_, _, err := e.run(Params{})
	if op.Code(err) != op.CodeAppKeyLost || !strings.Contains(err.Error(), "missing") || !strings.Contains(err.Error(), "settings/apps/nibfin-octo") {
		t.Fatalf("err = %v", err)
	}
	if len(e.opened) != 0 || len(e.deploys()) != 0 {
		t.Errorf("opened %v, deploys %d", e.opened, len(e.deploys()))
	}
}

func TestLostKeyWithUnverifiedSlugShowsTheNoticeBeforeCreating(t *testing.T) {
	for name, change := range map[string]func(e *env){
		"404":          func(e *env) { e.app.slug = "renamed" },
		"403":          func(e *env) { e.gh.routes["GET apps/nibfin-octo"] = ghAnswer{status: 403} },
		"other client": func(e *env) { e.app.clientID = "Iv23other" },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.installed()
			change(e)
			e.cf.secrets[secretKey] = "broken"
			e.app.hookSecret = testHookSec
			_, r, err := e.run(Params{})
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			// The notice comes with the create page itself, before any Create click.
			noticed := false
			for _, s := range e.ia.steps {
				if s.Provider == providerGitHub && strings.HasSuffix(s.URL, "/start") && strings.Contains(s.Message, "close GitHub's create page without clicking Create") &&
					strings.Contains(s.Message, "Iv23old") && strings.Contains(s.Message, "https://github.com/settings/apps") {
					noticed = true
				}
			}
			if !noticed {
				t.Errorf("no notice with the create page: %+v", e.ia.steps)
			}
			notes, _ := r[op.ResultNotes].([]string)
			if len(notes) != 1 || !strings.Contains(notes[0], "Iv23old") {
				t.Errorf("notes = %v", notes)
			}
		})
	}
}

func TestNotInstalledReopensOnlyAVerifiedInstallPage(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.app.installed = false
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !slices.Equal(e.opened, []string{"https://github.com/apps/nibfin-octo/installations/new"}) {
		t.Errorf("opened %v", e.opened)
	}
	if c := items(t, r)[idInstall]; c.Confirmed || c.State != stateInstallOpened {
		t.Errorf("install = %+v", c)
	}

	e = newEnv(t)
	e.installed()
	e.app.installed = false
	e.cf.vars[varSlug] = "old-slug"
	_, r, err = e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	c := items(t, r)[idInstall]
	if len(e.opened) != 0 || c.Confirmed || c.State != stateManualInstall || !strings.Contains(c.Reason, "https://github.com/settings/apps:") {
		t.Errorf("opened %v, install %+v", e.opened, c)
	}
	if app := r["app"].(map[string]any); app["slug"] != nil {
		t.Errorf("an unverified slug is reported: %v", app)
	}
}

func TestSelectedRepositoriesAreConfirmedWithANote(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.app.selection = "selected"
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	notes, _ := r[op.ResultNotes].([]string)
	if c := items(t, r)[idInstall]; !c.Confirmed || len(notes) != 1 {
		t.Errorf("install %+v, notes %v", c, notes)
	}
}

func TestOrgRefusalsComeBeforeAnyWrite(t *testing.T) {
	for name, c := range map[string]struct {
		membership ghAnswer
		code       string
	}{
		"member":     {ghAnswer{body: map[string]string{"state": "active", "role": "member"}}, op.CodeNotOrgAdmin},
		"pending":    {ghAnswer{body: map[string]string{"state": "pending", "role": "admin"}}, op.CodeNotOrgAdmin},
		"non-member": {ghAnswer{status: 404}, op.CodeNotOrgAdmin},
		"scope":      {ghAnswer{status: 403}, op.CodeScopeMissing},
		"error":      {ghAnswer{status: 500}, op.CodeGitHubAPIFailed},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.gh.routes["GET orgs/acme"] = ghAnswer{body: map[string]any{"login": "acme", "id": orgID}}
			e.gh.routes["GET user/memberships/orgs/acme"] = c.membership
			_, _, err := e.run(Params{Org: "acme"})
			if op.Code(err) != c.code || (c.code == op.CodeNotOrgAdmin && !strings.Contains(err.Error(), "acme")) {
				t.Errorf("err = %v", err)
			}
			if c.code == op.CodeScopeMissing && !strings.Contains(err.Error(), "gh auth refresh -s read:org") {
				t.Errorf("err = %v", err)
			}
			if e.boxes != 0 || len(e.cf.auth) != 0 {
				t.Errorf("wrote after the refusal: boxes %d", e.boxes)
			}
		})
	}
	e := newEnv(t)
	if _, _, err := e.run(Params{Org: "no/org"}); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("bad org: %v", err)
	}
	if _, _, err := e.run(Params{Org: "missing"}); op.Code(err) != op.CodeNotFound {
		t.Errorf("missing org: %v", err)
	}
}

func TestOrgAdminCreatesTheOrganizationsApp(t *testing.T) {
	e := newEnv(t)
	e.org = true
	e.app.hookSecret = testHookSec
	e.gh.routes["GET orgs/acme"] = ghAnswer{body: map[string]any{"login": "acme", "id": orgID}}
	e.gh.routes["GET user/memberships/orgs/acme"] = ghAnswer{body: map[string]string{"state": "active", "role": "admin"}}
	plan, r, err := e.run(Params{Org: "acme"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if plan.Steps[0].Action != "set up for organization" || plan.Steps[0].Target != "acme" {
		t.Errorf("owner step = %+v", plan.Steps[0])
	}
	if !strings.HasPrefix(e.actions[0], "https://github.com/organizations/acme/settings/apps/new?state=") {
		t.Errorf("action %q", e.actions[0])
	}
	if e.cf.vars[varOwnerType] != typeOrg || e.cf.vars[varOwnerID] != "77" || e.cf.vars[varOwner] != "acme" {
		t.Errorf("vars = %v", e.cf.vars)
	}
	if app := r["app"].(map[string]any); app["url"] != "https://github.com/organizations/acme/settings/apps/nibfin-acme" {
		t.Errorf("app = %v", app)
	}
}

func TestCallbackChecksTheState(t *testing.T) {
	e := newEnv(t)
	e.github = func(e *env, start string) {
		state, m := e.visit(start)
		if code := e.callback(m.RedirectURL, "wrong", testCode); code != http.StatusBadRequest {
			t.Errorf("wrong state answered %d", code)
		}
		createOnGitHub(e, start)
		if code := e.callback(m.RedirectURL, state, testCode); code != http.StatusConflict {
			t.Errorf("a second callback answered %d", code)
		}
	}
	e.app.hookSecret = testHookSec
	if _, _, err := e.run(Params{}); err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestConversionFailureIsReported(t *testing.T) {
	e := newEnv(t)
	e.gh.routes["POST app-manifests/"+testCode+"/conversions"] = ghAnswer{status: 422}
	_, _, err := e.run(Params{})
	if op.Code(err) != op.CodeAppManifestFailed {
		t.Fatalf("err = %v", err)
	}
	last := e.ia.steps[len(e.ia.steps)-1]
	if last.Provider != providerGitHub || last.Kind != op.StepFailed {
		t.Errorf("last step = %+v", last)
	}
	failed := false
	for _, ev := range e.events {
		if ev.ID == idApp && ev.Phase == op.PhaseFailed && ev.Code == op.CodeAppManifestFailed {
			failed = true
		}
	}
	if !failed {
		t.Errorf("events = %+v", e.events)
	}

	e = newEnv(t)
	e.github = func(e *env, start string) {
		state, m := e.visit(start)
		e.callback(m.RedirectURL, state, "bad code!")
	}
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeAppManifestFailed {
		t.Errorf("malformed code: %v", err)
	}
}

// cloudflare10034 is what wrangler prints when the account's email address
// is not verified.
const cloudflare10034 = "✘ [ERROR] A request to the Cloudflare API (/accounts/x/workers/scripts/nibfin-42) failed.\n  You need to verify your email address to use Workers. [code: 10034]"

func TestEarlyDeployFailureStopsBeforeTheApp(t *testing.T) {
	e := newEnv(t)
	e.box.keepErrs = []error{exited(t, 1)}
	e.box.deployStderr = cloudflare10034
	_, _, err := e.run(Params{})
	if op.Code(err) != op.CodeWorkerDeployFailed || !strings.Contains(err.Error(), "[code: 10034]") || !strings.Contains(err.Error(), "verify your email address") ||
		!strings.Contains(err.Error(), "No App was created") || !strings.Contains(err.Error(), "gh nibfin setup again") || strings.Contains(err.Error(), "settings/apps") {
		t.Fatalf("err = %v", err)
	}
	if len(e.opened) != 0 || len(e.manifests) != 0 || e.app.exists || slices.ContainsFunc(e.gh.calls, func(c string) bool { return strings.Contains(c, "conversions") }) {
		t.Errorf("opened %v, manifests %d, app %+v, calls %v", e.opened, len(e.manifests), e.app, e.gh.calls)
	}
	if d := e.deploys(); len(d) != 1 || d[0].argv[4] != "keep" || e.box.removed != 1 {
		t.Errorf("deploys %d, removed %d", len(d), e.box.removed)
	}
}

func TestDeployAfterCreateIsRetriedOnce(t *testing.T) {
	e := newEnv(t)
	e.app.hookSecret = testHookSec
	e.box.secretsErrs = []error{exited(t, 1)}
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	d := e.deploys()
	if len(d) != 3 || d[1].argv[4] != "secrets" || d[2].argv[4] != "secrets" || e.box.stdins[len(e.box.stdins)-1] == "" {
		t.Errorf("deploys = %d", len(d))
	}
	defaultCodeUpdate(t, d)
	if e.cf.secrets[secretKey] != testPEM || e.cf.secrets[secretWebhook] != testHookSec || e.cf.vars[varClientID] != "Iv23new" {
		t.Errorf("secrets %v, vars %v", e.cf.secrets, e.cf.vars)
	}
	if c := items(t, r)[idSecrets]; !c.Confirmed || c.State != stateCreated {
		t.Errorf("secrets = %+v", c)
	}
	e.leaks(r, err)
}

func TestDeployFailureAfterCreateSaysToDeleteTheApp(t *testing.T) {
	e := newEnv(t)
	e.box.secretsErrs = []error{exited(t, 1), exited(t, 1)}
	_, r, err := e.run(Params{})
	if op.Code(err) != op.CodeWorkerDeployFailed || !strings.Contains(err.Error(), "settings/apps/nibfin-octo") || !strings.Contains(err.Error(), "deploy refused") ||
		!strings.Contains(err.Error(), "has no key anywhere") {
		t.Fatalf("err = %v", err)
	}
	if len(e.deploys()) != 3 || e.box.removed != 1 {
		t.Errorf("deploys %d, removed %d", len(e.deploys()), e.box.removed)
	}
	e.leaks(r, err)
}

func TestDeployAfterCreateIsNotRetriedWhenPodmanFails(t *testing.T) {
	e := newEnv(t)
	e.box.secretsErrs = []error{exited(t, 125)}
	_, _, err := e.run(Params{})
	if op.Code(err) != op.CodePodmanFailed || !strings.Contains(err.Error(), "settings/apps/nibfin-octo") {
		t.Fatalf("err = %v", err)
	}
	if len(e.deploys()) != 2 {
		t.Errorf("deploys %d", len(e.deploys()))
	}
}

func TestRecordedAppNotFoundKeepsItsVarsInTheEarlyDeploy(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.app.slug = "renamed"
	e.cf.secrets[secretKey] = "broken"
	var early map[string]string
	e.github = func(e *env, start string) {
		early = maps.Clone(e.cf.vars)
		createOnGitHub(e, start)
	}
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if early[varClientID] != "Iv23old" || early[varSlug] != "nibfin-octo" || early[varOwner] != "Octo" {
		t.Errorf("vars when the create page opened = %v", early)
	}
	d := e.deploys()
	if len(d) != 2 || d[0].argv[4] != "keep" || d[0].stdin != nil {
		t.Errorf("deploys = %d", len(d))
	}
	if c := items(t, r)[idWorker]; !c.Confirmed || c.State != stateUpdated {
		t.Errorf("worker = %+v", c)
	}
}

func TestRedoAfterTheEarlyDeployCreatesTheApp(t *testing.T) {
	e := newEnv(t)
	e.app.hookSecret = testHookSec
	// An earlier run deployed the Worker code and stopped before Create.
	e.cf.subdomain = "octo"
	e.cf.exists = true
	e.cf.vars = map[string]string{varOwner: "Octo", varOwnerID: "42", varOwnerType: typeUser}
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got := items(t, r)
	if c := got[idApp]; !c.Confirmed || c.State != stateCreated {
		t.Errorf("app = %+v", c)
	}
	if c := got[idWorker]; !c.Confirmed || c.State != stateUpdated {
		t.Errorf("worker = %+v", c)
	}
	if len(e.manifests) != 1 || e.cf.vars[varClientID] != "Iv23new" || e.cf.secrets[secretKey] != testPEM {
		t.Errorf("manifests %d, vars %v", len(e.manifests), e.cf.vars)
	}
}
func TestSecretFromUsWhenGitHubIssuesNone(t *testing.T) {
	e := newEnv(t)
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if e.wk.syncs != 1 || len(e.cf.secrets[secretWebhook]) != 64 || !items(t, r)[idHook].Confirmed {
		t.Errorf("syncs %d, secret %q, hook %+v", e.wk.syncs, e.cf.secrets[secretWebhook], items(t, r)[idHook])
	}
}

func TestSeveralCloudflareAccounts(t *testing.T) {
	other := "fedcba9876543210fedcba9876543210"
	e := newEnv(t)
	e.cf.accounts = append(e.cf.accounts, cfAccount{ID: other, Name: "Work"})
	_, _, err := e.run(Params{})
	if op.Code(err) != op.CodeCloudflareAccountAmbiguous || !strings.Contains(err.Error(), "Work ("+other+")") || !strings.Contains(err.Error(), accountEnv) {
		t.Fatalf("err = %v", err)
	}
	if len(e.cf.puts) != 0 || len(e.deploys()) != 0 {
		t.Errorf("wrote: puts %v", e.cf.puts)
	}

	e = newEnv(t)
	e.installed()
	e.cf.accounts = append(e.cf.accounts, cfAccount{ID: other, Name: "Work"})
	e.env[accountEnv] = testAccount
	if _, _, err := e.run(Params{}); err != nil {
		t.Errorf("with %s: %v", accountEnv, err)
	}

	e = newEnv(t)
	e.cf.accounts = nil
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeCloudflareAccountAmbiguous {
		t.Errorf("no account: %v", err)
	}
}

func TestCancelWhileWaitingRemovesTheContainer(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.github = func(*env, string) { cancel() }
	o := New(Params{Interact: e.ia})
	_, _, err := op.Run(ctx, o, yes{})
	if op.Code(err) != op.CodeCancelled || e.box.removed != 1 {
		t.Errorf("err %v, removed %d", err, e.box.removed)
	}
}

func TestWorkerErrorsKeepTheirCode(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.wk.failCode = "NOT_OWNER"
	_, _, err := e.run(Params{})
	if op.Code(err) != op.CodeWorkerError || !strings.Contains(err.Error(), "NOT_OWNER") {
		t.Errorf("err = %v", err)
	}
}

func TestLoginAndTokenFailures(t *testing.T) {
	e := newEnv(t)
	e.box.loginErr = exitErr{1}
	_, _, err := e.run(Params{})
	if op.Code(err) != op.CodePodmanFailed {
		// exitErr is not an *exec.ExitError, so it reads as podman's.
		t.Errorf("login: %v", err)
	}
	if last := e.ia.steps[len(e.ia.steps)-1]; last.Kind != op.StepFailed || last.Provider != providerCloudflare {
		t.Errorf("last step %+v", last)
	}

	e = newEnv(t)
	e.box.tokenOut = "not json"
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeCloudflareLoginFailed {
		t.Errorf("token: %v", err)
	}
}

func TestPlanRefusals(t *testing.T) {
	e := newEnv(t)
	if _, err := New(Params{}).Plan(context.Background()); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("no io: %v", err)
	}
	e.host.stopped = true
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeMachineStopped {
		t.Errorf("stopped: %v", err)
	}
	e.host.stopped = false
	latestImage = func(context.Context) (string, error) { return "", op.Errorf(op.CodeImageUnverified, "no") }
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeImageUnverified {
		t.Errorf("image: %v", err)
	}
	detectHost = func(context.Context) (podmanHost, error) { return nil, op.Errorf(op.CodePodmanMissing, "no podman") }
	latestImage = func(context.Context) (string, error) { return testRef, nil }
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodePodmanMissing {
		t.Errorf("host: %v", err)
	}
	e.gh.routes["GET user"] = ghAnswer{status: 500}
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("user: %v", err)
	}
	e.gh.routes["GET user"] = ghAnswer{body: map[string]any{"login": "bad login", "id": 1}}
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("bad user: %v", err)
	}
	newGitHub = func() (restClient, error) { return nil, op.Errorf(op.CodeAuthUnavailable, "no") }
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("client: %v", err)
	}
	if err := New(Params{Interact: e.ia}).Apply(context.Background(), op.Plan{}); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("apply without plan: %v", err)
	}
}

func TestImageIsPulledWhenMissing(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.host.present = false
	plan, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if plan.Steps[1].NoChange || !items(t, r)[idImage].Confirmed {
		t.Errorf("image step %+v, item %+v", plan.Steps[1], items(t, r)[idImage])
	}
}

func TestCloudflareReadFailures(t *testing.T) {
	for _, path := range []string{"/accounts", "/workers/subdomain", "/settings", "/secrets"} {
		e := newEnv(t)
		e.installed()
		e.cf.failPath = path
		_, _, err := e.run(Params{})
		if op.Code(err) != op.CodeCloudflareAPIFailed || !strings.Contains(err.Error(), "code 10013") {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestTerminalMode(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.app.installed = false
	dir := t.TempDir()
	errFile, err := os.Create(filepath.Join(dir, "err"))
	if err != nil {
		t.Fatal(err)
	}
	defer errFile.Close()
	term := &op.Terminal{In: errFile, Out: errFile, Err: errFile}
	if _, _, err := e.run(Params{Terminal: term}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if e.box.cmds[0].term != term {
		t.Errorf("login not attached: %+v", e.box.cmds[0])
	}
	b, _ := os.ReadFile(errFile.Name())
	if !strings.Contains(string(b), "Install the Nibfin App") || len(e.ia.steps) != 0 {
		t.Errorf("terminal got %q, steps %v", b, e.ia.steps)
	}
	openBrowser = func(string) error { return errors.New("no browser") }
	e.app.installed = false
	if _, _, err := e.run(Params{Terminal: term}); err != nil {
		t.Fatalf("run: %v", err)
	}
	b, _ = os.ReadFile(errFile.Name())
	if !strings.Contains(string(b), "cannot open a browser") {
		t.Errorf("terminal got %q", b)
	}
	e.box.loginErr = exitErr{1}
	if _, _, err := e.run(Params{Terminal: term}); err == nil {
		t.Errorf("a failed terminal login passed")
	}
}

func TestDeviceScannerSplitsChunks(t *testing.T) {
	var steps []op.LoginStep
	d := &deviceScanner{emit: func(s op.LoginStep) { steps = append(steps, s) }}
	for _, chunk := range []string{"Visit \x1b[4mhttps://dash.cloud", "flare.com/device\x1b[0m\r\nCode: WXYZ", "-1234\n", "again https://x.example WXYZ-9999\n"} {
		if n, err := d.Write([]byte(chunk)); n != len(chunk) || err != nil {
			t.Fatal(n, err)
		}
	}
	if len(steps) != 2 || steps[0].URL != "https://dash.cloudflare.com/device" || steps[1].Code != "WXYZ-1234" {
		t.Errorf("steps = %+v", steps)
	}
	d.Write([]byte(strings.Repeat("x", maxScan+10)))
	if len(d.tail) > maxScan {
		t.Errorf("tail %d", len(d.tail))
	}
}

func TestNames(t *testing.T) {
	long := owner{Login: strings.Repeat("a", 30), ID: 5, Type: typeUser}
	if long.appName() != "Nibfin 5" || long.defaultSlug() != "nibfin-5" {
		t.Errorf("long name %q", long.appName())
	}
	o := owner{Login: "Octo", ID: 42, Type: typeUser}
	if o.workerName() != "nibfin-42" || o.appName() != "Nibfin Octo" || o.defaultSlug() != "nibfin-octo" || o.newAppURL() != "https://github.com/settings/apps/new" {
		t.Errorf("names %q %q %q", o.workerName(), o.appName(), o.defaultSlug())
	}
	c := subdomainCandidates("Octo")
	if len(c) != 3 || c[0] != "octo" || c[1] != "octo-nibfin" || !strings.HasPrefix(c[2], "octo-") || len(c[2]) != 9 {
		t.Errorf("candidates %v", c)
	}
}

func TestCloudflareFailureText(t *testing.T) {
	f := &cfFailure{method: "PUT", path: "/x", status: 409}
	if !taken(f) || f.Error() != "Cloudflare API PUT /x: HTTP 409" {
		t.Errorf("409: %v", f)
	}
	if taken(&cfFailure{status: 400, errs: []cfMessage{{Code: 1, Message: "bad name"}}}) || taken(errors.New("x")) || taken(&cfFailure{status: 500}) {
		t.Error("not a conflict read as taken")
	}
	if notFound(errors.New("x")) {
		t.Error("notFound")
	}
	if err := cfError(context.Background(), f); op.Code(err) != op.CodeCloudflareAPIFailed {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := cfError(ctx, f); op.Code(err) != op.CodeCancelled {
		t.Error(err)
	}
}

func TestStatusShapeIsChecked(t *testing.T) {
	for _, s := range []string{
		`{"key":"weird"}`,
		`{"key":"usable"}`,
		`{"key":"usable","hook":{"url":"u","url_matches":true,"secret":"odd"},"installed":true}`,
	} {
		var st appStatus
		_ = json.Unmarshal([]byte(s), &st)
		if st.valid() == nil {
			t.Errorf("%s passed", s)
		}
	}
}
