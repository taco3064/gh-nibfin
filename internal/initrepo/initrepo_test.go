package initrepo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/setup"
)

const (
	token   = "ghu_test"
	joinKey = "host-key:5"
	planURL = "/installations/5/repos/o/r/init/plan"
	applyU  = "/installations/5/repos/o/r/init/apply"
	readU   = "/installations/5/repos/o/r/init/readback"
)

type answer struct {
	status int
	body   any
}

func ok(body any) answer { return answer{200, body} }

func refuse(status int, code string, details map[string]any) answer {
	body := map[string]any{"code": code, "message": code + " happened"}
	for k, v := range details {
		body[k] = v
	}
	return answer{status, body}
}

// fake is GitHub as init reads it with the gh login, the Worker and the
// station of this machine. log is their writes and the Worker's requests in
// order.
type fake struct {
	t       *testing.T
	admin   bool
	repoErr error
	covered bool
	// answers are each route's, in order; the last one repeats.
	answers map[string][]answer
	bodies  map[string][]map[string]string
	log     []string

	// needAuth refuses every token request that cannot reach a person, until
	// one does.
	needAuth bool

	station, joined bool
	failReadBack    error
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type githubFake struct{ f *fake }

func (g githubFake) DoWithContext(_ context.Context, method, p string, _ io.Reader, out any) error {
	if method != http.MethodGet {
		g.f.t.Errorf("init sent %s %s with the gh login", method, p)
	}
	var v any
	switch p {
	case "user":
		v = map[string]any{"login": "me", "id": 7}
	case "repos/o/r":
		if g.f.repoErr != nil {
			return g.f.repoErr
		}
		v = map[string]any{"full_name": "o/r", "permissions": map[string]bool{"admin": g.f.admin}}
	default:
		return fmt.Errorf("unexpected read %s", p)
	}
	b, _ := json.Marshal(v)
	return json.Unmarshal(b, out)
}

func (f *fake) serve(r *http.Request) (*http.Response, error) {
	if got := r.Header.Get("Authorization"); got != "Bearer "+token {
		f.t.Errorf("%s with %q", r.URL.Path, got)
	}
	a := ok(map[string]any{"installed": f.covered, "installation": map[string]any{"id": 5}, "repos": []string{"o/r"}})
	if r.URL.Path != "/installed" {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.bodies[r.URL.Path] = append(f.bodies[r.URL.Path], body)
		f.log = append(f.log, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		list := f.answers[r.URL.Path]
		if len(list) == 0 {
			f.t.Errorf("unexpected request %s", r.URL.Path)
			list = []answer{refuse(500, "NONE", nil)}
		}
		a = list[0]
		if len(list) > 1 {
			f.answers[r.URL.Path] = list[1:]
		}
	}
	b, _ := json.Marshal(a.body)
	return &http.Response{StatusCode: a.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
}

type fakeStation struct {
	f            *fake
	installation int64
	steps        []op.Step
}

func (j *fakeStation) Plan(context.Context) ([]op.Step, error) {
	j.steps = nil
	switch {
	case !j.f.station:
	case j.installation == 0:
		j.steps = []op.Step{{ID: op.StationItem, Action: "serve the installation", Target: "nibfin-host", AfterStart: true}}
	default:
		j.steps = []op.Step{{ID: joinKey, Action: "register host", Target: "box", NoChange: j.f.joined}}
	}
	return j.steps, nil
}

func (j *fakeStation) Apply(context.Context) error {
	if j.f.station && !j.f.joined {
		j.f.log = append(j.f.log, "JOIN")
		j.f.joined = true
	}
	return nil
}

func (j *fakeStation) ReadBack(_ context.Context, checks *op.Checks) error {
	checks.Expect(j.steps...)
	for _, s := range j.steps {
		checks.Set(s, j.f.joined && j.f.failReadBack == nil, "registered", "not registered")
	}
	return j.f.failReadBack
}

func (j *fakeStation) State() string {
	if j.f.station {
		return op.StationJoined
	}
	return op.StationNone
}

func (j *fakeStation) Notes() []string { return []string{"station note"} }

func newFake(t *testing.T) *fake {
	t.Helper()
	f := &fake{t: t, admin: true, covered: true, station: true, answers: map[string][]answer{}, bodies: map[string][]map[string]string{}}
	oldClient, oldToken, oldJoin, oldTransport := newClient, useToken, newJoin, nibfinapp.HTTPClient.Transport
	t.Cleanup(func() {
		newClient, useToken, newJoin, nibfinapp.HTTPClient.Transport = oldClient, oldToken, oldJoin, oldTransport
	})
	newClient = func(string) (setup.RESTClient, error) { return githubFake{f}, nil }
	useToken = func(_ context.Context, _ appauth.GitHub, o appauth.IO, use func(string) error) error {
		if f.needAuth && o.Interact == nil && o.Terminal == nil {
			return appauth.ErrNeeded
		}
		f.needAuth = false
		return use(token)
	}
	newJoin = func(_, installation int64, _ *op.Terminal, _ op.Interactor) stationJoin {
		return &fakeStation{f: f, installation: installation}
	}
	nibfinapp.HTTPClient.Transport = roundTrip(f.serve)
	return f
}

func step(id string, noChange bool) map[string]any {
	return map[string]any{"id": id, "action": "do " + id, "target": "o/r", "detail": "d", "current": "c", "next": "n", "noChange": noChange}
}

func planned(steps ...map[string]any) map[string]any {
	return map[string]any{"state": "planned", "repo": "o/r", "admin": true, "steps": steps, "notes": []string{"worker note"}, "hash": "abc"}
}

func done(state string, ids ...string) map[string]any {
	steps := []any{}
	for _, id := range ids {
		steps = append(steps, map[string]any{"id": id, "done": true})
	}
	return map[string]any{"state": state, "steps": steps}
}

func check(id string, confirmed bool, state, problem string) map[string]any {
	return map[string]any{"id": id, "confirmed": confirmed, "state": state, "problem": problem}
}

func confirmed(checks ...map[string]any) map[string]any {
	return map[string]any{"state": "confirmed", "repo": "o/r", "registered": true, "visibility": "public", "labels": []string{"scope"},
		"manual": map[string]string{"url": "https://github.com/o/r/settings", "instruction": "set it"}, "cleanupPr": "https://github.com/o/r/pull/1",
		"ruleset": map[string]any{"available": false}, "notes": []string{"worker note"}, "stations": 1, "steps": checks, "discovery": "x"}
}

// admin is a fake with a plan that registers and creates one label.
func admin(t *testing.T) *fake {
	f := newFake(t)
	f.answers[planURL] = []answer{ok(planned(step("register", false), step("label:scope", false), step("pr", true)))}
	f.answers[applyU] = []answer{ok(done("applied", "register", "label:scope"))}
	f.answers[readU] = []answer{ok(confirmed(check("register", true, "registered", ""), check("label:scope", true, "present", ""), check("pr", true, "open", "")))}
	return f
}

type interactor struct{}

func (interactor) Step(op.LoginStep)                    {}
func (interactor) Code(context.Context) (string, error) { return "", nil }

type yes struct{}

func (yes) Confirm(op.Plan) (bool, error) { return true, nil }

func run(repo string) (op.Plan, op.Result, []string, error) {
	var phases []string
	ctx := op.WithProgress(context.Background(), func(e op.Event) { phases = append(phases, e.ID+" "+e.Phase) })
	p, res, err := op.Run(ctx, New(Params{Repo: repo, Interact: interactor{}}), yes{})
	return p, res, phases, err
}

func ids(steps []op.Step) []string {
	out := []string{}
	for _, s := range steps {
		out = append(out, s.ID)
	}
	return out
}

func items(res op.Result) map[string]op.Check {
	out := map[string]op.Check{}
	list, _ := res[op.ResultItems].([]op.Check)
	for _, c := range list {
		out[c.ID] = c
	}
	return out
}

func TestInit(t *testing.T) {
	f := admin(t)
	p, res, phases, err := run("github.com/o/r")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Confirm || !reflect.DeepEqual(ids(p.Steps), []string{"register", "label:scope", "pr", joinKey}) || !reflect.DeepEqual(p.Notes, []string{"worker note", "station note"}) {
		t.Errorf("plan = %+v", p)
	}
	if !reflect.DeepEqual(f.log, []string{"plan", "apply", "JOIN", "readback"}) || f.bodies[applyU][0]["hash"] != "abc" {
		t.Errorf("log = %v, %v", f.log, f.bodies)
	}
	if want := []string{"register started", "label:scope started", "register done", "label:scope done"}; !reflect.DeepEqual(phases, want) {
		t.Errorf("progress = %v", phases)
	}
	for id, c := range items(res) {
		if !c.Confirmed {
			t.Errorf("%s = %+v", id, c)
		}
	}
	if items(res)["register"].State != "registered" {
		t.Errorf("register = %+v", items(res)["register"])
	}
	keys := []string{}
	for k := range res {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if want := []string{"admin", "cleanupPr", "installation", "items", "labels", "manual", "notes", "registered", "repo", "ruleset", "station", "visibility", "workerUrl"}; !reflect.DeepEqual(keys, want) {
		t.Errorf("keys = %v", keys)
	}
	if _, ok := res["manual"].(map[string]string); !ok || res["installation"] != int64(5) || res["repo"] != "github.com/o/r" {
		t.Errorf("result = %#v", res)
	}
}

func TestInitRerun(t *testing.T) {
	f := admin(t)
	f.joined, f.admin = true, false
	f.answers[planURL] = []answer{ok(planned(step("register", true)))}
	f.answers[applyU] = []answer{ok(done("applied"))}
	f.answers[readU] = []answer{ok(confirmed(check("register", true, "registered", "")))}
	_, res, phases, err := run("github.com/o/r")
	if err != nil || len(phases) != 0 || items(res)["register"].State != "No change needed" || res["admin"] != false {
		t.Errorf("rerun = %v, %v, %+v", err, phases, res)
	}
}

func TestInitStopsBeforeWriting(t *testing.T) {
	f := newFake(t)
	f.covered, f.admin = false, false
	_, _, _, err := run("github.com/o/r")
	if op.Code(err) != op.CodeAppNotInstalled || !strings.Contains(err.Error(), "ask an admin of o/r") || !strings.Contains(err.Error(), nibfinapp.InstallURL()) || len(f.log) != 0 {
		t.Errorf("not installed = %v, %v", err, f.log)
	}
	if _, _, _, err := run("ghe.example/o/r"); op.Code(err) != op.CodeInvalidArgument || !strings.Contains(err.Error(), "only there") {
		t.Errorf("host = %v", err)
	}
	if _, _, _, err := run("o/r"); op.Code(err) != op.CodeInvalidRepo {
		t.Errorf("repo = %v", err)
	}
	t.Setenv(profile.Env, "test")
	if _, _, _, err := run("ghe.example/o/r"); op.Code(err) != op.CodeInvalidArgument || !strings.Contains(err.Error(), "the profile test works only") {
		t.Errorf("profile host = %v", err)
	}
	f.repoErr = fmt.Errorf("HTTP 404")
	if _, _, _, err := run("github.com/o/r"); op.Code(err) != op.CodeRepoUnreadable {
		t.Errorf("unreadable = %v", err)
	}
}

func partial(discovery string) map[string]any {
	return map[string]any{"state": "partial", "steps": []any{}, "discovery": discovery}
}

func TestInitContinuesPartialAnswers(t *testing.T) {
	f := admin(t)
	f.answers[planURL] = []answer{ok(partial("d1")), ok(planned(step("register", false), step("label:scope", false)))}
	f.answers[applyU] = []answer{ok(done("partial", "register")), ok(partial("d2")), ok(done("applied", "label:scope"))}
	f.answers[readU] = []answer{ok(partial("d3")), ok(confirmed(check("register", true, "registered", ""), check("label:scope", true, "present", "")))}
	_, _, phases, err := run("github.com/o/r")
	if err != nil {
		t.Fatal(err)
	}
	if f.bodies[planURL][1]["discovery"] != "d1" || f.bodies[applyU][2]["discovery"] != "d2" || f.bodies[applyU][2]["hash"] != "abc" || f.bodies[readU][1]["discovery"] != "d3" {
		t.Errorf("bodies = %v", f.bodies)
	}
	if want := []string{"register started", "label:scope started", "register done", "label:scope done"}; !reflect.DeepEqual(phases, want) {
		t.Errorf("progress = %v", phases)
	}
}

func TestInitStopsWithoutProgress(t *testing.T) {
	for what, url := range map[string]string{"plan": planURL, "apply": applyU, "read-back": readU} {
		f := admin(t)
		f.answers[url] = []answer{ok(partial("same"))}
		_, _, _, err := run("github.com/o/r")
		if op.Code(err) != op.CodeWorkerError || !strings.Contains(err.Error(), "could not finish init's "+what) || len(f.bodies[url]) > 3 {
			t.Errorf("%s: %v after %d requests", what, err, len(f.bodies[url]))
		}
	}
}

// A step the final answer still lists as not done is not reported done.
func TestInitUndoneStep(t *testing.T) {
	f := admin(t)
	f.answers[applyU] = []answer{ok(map[string]any{"state": "applied", "steps": []any{map[string]any{"id": "register", "done": true}, map[string]any{"id": "label:scope", "done": false}}})}
	_, _, phases, _ := run("github.com/o/r")
	if !slices.Contains(phases, "label:scope failed") || !slices.Contains(phases, "register done") {
		t.Errorf("progress = %v", phases)
	}
}

func TestInitRefusals(t *testing.T) {
	for code, want := range map[string]string{
		"PLAN_CHANGED": op.CodeNotApplied, "SCOPE_MISSING": op.CodeScopeMissing, "REPO_UNREADABLE": op.CodeRepoUnreadable,
		"REPO_WRITE_FAILED": op.CodeRepoWriteFailed, "GITHUB_API_FAILED": op.CodeGitHubAPIFailed, "WORKFLOWS_UNREADABLE": op.CodeWorkflowsUnreadable,
		"APP_NOT_INSTALLED": op.CodeAppNotInstalled, "REPO_WRITE_REQUIRED": op.CodeWorkerError,
	} {
		f := admin(t)
		f.answers[applyU] = []answer{refuse(409, code, map[string]any{"install_url": "https://github.com/apps/x"})}
		_, _, phases, err := run("github.com/o/r")
		if op.Code(err) != want || slices.Contains(f.log, "JOIN") || !slices.Contains(phases, "register failed") {
			t.Errorf("%s: %v, %v, %v", code, err, f.log, phases)
		}
		if code == "APP_NOT_INSTALLED" && !strings.Contains(err.Error(), "https://github.com/apps/x") {
			t.Errorf("no install link: %v", err)
		}
		if code == "PLAN_CHANGED" && !strings.Contains(err.Error(), "changed since the plan; run gh nibfin init again") {
			t.Errorf("message = %v", err)
		}
	}
}

func TestInitReadsBackDifferent(t *testing.T) {
	f := admin(t)
	f.answers[readU] = []answer{refuse(409, "NOT_APPLIED", map[string]any{"visibility": "private", "notes": []string{"n"}, "steps": []any{
		check("register", true, "registered", ""), check("label:scope", false, "absent", "label scope is absent")}})}
	_, res, _, err := run("github.com/o/r")
	if op.Code(err) != op.CodeNotApplied || !strings.Contains(err.Error(), "reads back different: label scope is absent") {
		t.Fatalf("err = %v", err)
	}
	if c := items(res)["label:scope"]; c.Confirmed || c.Reason != "label scope is absent" || c.State != "absent" || res["visibility"] != "private" {
		t.Errorf("result = %+v", res)
	}

	f = admin(t)
	f.failReadBack = op.Errorf(op.CodeStationMissing, "the station does not serve installation 5")
	if _, res, _, err := run("github.com/o/r"); op.Code(err) != op.CodeNotApplied || items(res)[joinKey].Confirmed {
		t.Errorf("station = %v, %+v", err, res)
	}
}

func TestInitDropsControlCharacters(t *testing.T) {
	f := admin(t)
	s := step("register", false)
	s["detail"] = "a\x1b[31mb"
	plan := planned(s)
	plan["notes"] = []string{"n\x07"}
	f.answers[planURL] = []answer{ok(plan)}
	read := confirmed(check("register", false, "x\x1b", "bad\x1b"))
	read["labels"], read["notes"] = []string{"l\x1b"}, []string{"m\x1b"}
	f.answers[readU] = []answer{ok(read)}
	p, res, _, err := run("github.com/o/r")
	if p.Steps[0].Detail != "a[31mb" || p.Notes[0] != "n" || err == nil || strings.Contains(err.Error(), "\x1b") {
		t.Errorf("plan = %+v, %v", p, err)
	}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), `\u001b`) {
		t.Errorf("result = %s", b)
	}
}

// Without a usable token the preview has the authorization and a placeholder;
// Apply continues when the Worker then changes nothing but the registration.
func TestInitAfterAuthorization(t *testing.T) {
	f := admin(t)
	f.needAuth = true
	f.answers[planURL] = []answer{ok(planned(step("register", false), step("label:scope", true)))}
	f.answers[applyU] = []answer{ok(done("applied", "register"))}
	p, res, phases, err := run("github.com/o/r")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids(p.Steps), []string{"login:nibfin", "init", op.StationItem}) || !p.Steps[1].AfterStart {
		t.Errorf("plan = %+v", p.Steps)
	}
	if !reflect.DeepEqual(f.log, []string{"plan", "apply", "JOIN", "readback"}) {
		t.Errorf("log = %v", f.log)
	}
	if got := items(res); !got["login:nibfin"].Confirmed || !got["register"].Confirmed || !got[joinKey].Confirmed {
		t.Errorf("items = %+v", got)
	}
	if want := []string{"login:nibfin started", "login:nibfin done", "init started", "init done", "register started", "register done"}; !reflect.DeepEqual(phases, want) {
		t.Errorf("progress = %v", phases)
	}

	// Any other change was not previewed, so nothing is written.
	f = admin(t)
	f.needAuth = true
	_, _, phases, err = run("github.com/o/r")
	if op.Code(err) != op.CodeNotApplied || !strings.Contains(err.Error(), "authorized as me; run gh nibfin init again to review init's plan") {
		t.Errorf("err = %v", err)
	}
	if !reflect.DeepEqual(f.log, []string{"plan"}) || !slices.Contains(phases, "init failed") {
		t.Errorf("log = %v, %v", f.log, phases)
	}

	f = admin(t)
	f.needAuth, f.covered = true, false
	if _, _, _, err := run("github.com/o/r"); op.Code(err) != op.CodeAppNotInstalled {
		t.Errorf("not installed = %v", err)
	}
}

func TestApplyAndReadBackNeedAPlan(t *testing.T) {
	o := New(Params{})
	if err := o.Apply(context.Background(), op.Plan{}); op.Code(err) != op.CodeInvalidArgument {
		t.Error(err)
	}
	if _, err := o.ReadBack(context.Background(), op.Plan{}); op.Code(err) != op.CodeInvalidArgument {
		t.Error(err)
	}
}
