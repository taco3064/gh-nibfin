package initrepo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/templates"
	"github.com/taco3064/gh-nibfin/internal/workflowpr"
)

const (
	issueP   = ".github/workflows/nibfin-issue.yml"
	sharedP  = ".github/workflows/nibfin-shared-runner.yml"
	jobP     = ".github/workflows/nibfin-job.yml"
	requestP = ".github/workflows/nibfin-runner-request.yml"
	// userID is the current gh user's id; repoID the target's id.
	userID = int64(7)
	repoID = int64(99)
)

type fakePR struct {
	number int
	head   string
	state  string
}

// fakeGitHub is an in-memory GitHub behind the REST paths init uses. The
// target is o/<name>.
type fakeGitHub struct {
	name          string
	private       bool
	visibility    string
	admin         bool
	prPolicy      *string
	deleteOnMerge bool
	merges        map[string]bool // allow_merge_commit, allow_squash_merge, allow_rebase_merge
	dropMerges    bool            // GitHub does not report them
	// rulesets by id, each with its source_type; protection is the
	// required status checks of the default branch, nil when unprotected.
	rulesets     map[int64]map[string]any
	protection   *fakeChecks
	rulesetPUTs  int
	rulesetPOSTs int
	// ciChecks is what the CI job search finds.
	ciChecks      templates.CheckNames
	labels        []string // names as GitHub has them
	scopes        *string  // nil: no X-OAuth-Scopes header
	defaultBranch string
	commits       map[string]map[string]string
	parents       map[string][]string // commit SHA -> parent SHAs
	refs          map[string]string
	prs           []*fakePR
	fail          map[string]error
	persist       bool // keeps each fail failing, past the retries of a create
	calls         []string
	n             int
	// appOwner is the owner id of the App under the user's default slug, 0
	// when there is none (an account without setup); appStatus answers
	// that read with an error status instead.
	appOwner  int64
	appStatus int
	// user is the current gh user's login, o when empty.
	user string
}

func (f *fakeGitHub) login() string {
	if f.user == "" {
		return "o"
	}
	return f.user
}

func strp(s string) *string { return &s }

func newFake(name string) *fakeGitHub {
	return &fakeGitHub{
		name:          name,
		admin:         true,
		prPolicy:      strp("all"),
		deleteOnMerge: true,
		merges:        map[string]bool{"allow_merge_commit": true, "allow_squash_merge": true, "allow_rebase_merge": true},
		rulesets:      map[int64]map[string]any{},
		ciChecks:      templates.CheckNames{Checks: []templates.RequiredCheck{{Context: "CI", IntegrationID: 15368}}},
		scopes:        strp("repo, workflow, read:org"),
		defaultBranch: "main",
		commits:       map[string]map[string]string{"c0": {"README.md": "hi"}},
		refs:          map[string]string{"main": "c0"},
		parents:       map[string][]string{},
	}
}

func (f *fakeGitHub) base() string { return "repos/o/" + f.name }

func (f *fakeGitHub) writes() []string {
	var out []string
	for _, c := range f.calls {
		if !strings.HasPrefix(c, "GET ") {
			out = append(out, c)
		}
	}
	return out
}

func httpErr(code int, msg string) error { return &api.HTTPError{StatusCode: code, Message: msg} }

func (f *fakeGitHub) RequestWithContext(_ context.Context, method, p string, _ io.Reader) (*http.Response, error) {
	f.calls = append(f.calls, method+" "+p)
	if method != http.MethodGet || p != "user" {
		return nil, fmt.Errorf("unexpected request %s %s", method, p)
	}
	h := http.Header{}
	if f.scopes != nil {
		h.Set("X-OAuth-Scopes", *f.scopes)
	}
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader("{}"))}, nil
}

func (f *fakeGitHub) DoWithContext(_ context.Context, method, p string, body io.Reader, response any) error {
	u, err := url.Parse(p)
	if err != nil {
		return err
	}
	key := method + " " + u.Path
	f.calls = append(f.calls, key)
	if e := f.fail[key]; e != nil {
		if !f.persist {
			delete(f.fail, key)
		}
		return e
	}
	var in map[string]any
	if body != nil {
		if err := json.NewDecoder(body).Decode(&in); err != nil {
			return err
		}
	}
	out, err := f.serve(method, u, in)
	if err != nil || response == nil {
		return err
	}
	b, _ := json.Marshal(out)
	return json.Unmarshal(b, response)
}

func (f *fakeGitHub) label(name string) int {
	for i, l := range f.labels {
		if strings.EqualFold(l, name) {
			return i
		}
	}
	return -1
}

func (f *fakeGitHub) serve(method string, u *url.URL, in map[string]any) (any, error) {
	base := f.base()
	p := u.Path
	switch {
	case method == http.MethodGet && p == "user":
		return map[string]any{"login": f.login(), "id": userID}, nil
	case method == http.MethodGet && strings.HasPrefix(p, "apps/"):
		if f.appStatus != 0 {
			return nil, httpErr(f.appStatus, "fake")
		}
		slug := "nibfin-" + strings.ToLower(f.login()) + profile.Suffix()
		if f.appOwner == 0 || p != "apps/"+slug {
			return nil, httpErr(404, "Not Found")
		}
		return map[string]any{"id": 9, "slug": slug, "client_id": "Iv1", "owner": map[string]any{"login": f.login(), "id": f.appOwner}}, nil
	case method == http.MethodGet && p == base:
		r := map[string]any{
			"id": repoID, "full_name": "o/" + f.name, "default_branch": f.defaultBranch, "private": f.private,
			"delete_branch_on_merge": f.deleteOnMerge, "permissions": map[string]bool{"admin": f.admin},
		}
		if f.visibility != "" {
			r["visibility"] = f.visibility
		}
		if f.prPolicy != nil {
			r["pull_request_creation_policy"] = *f.prPolicy
		}
		if !f.dropMerges {
			for k, v := range f.merges {
				r[k] = v
			}
		}
		return r, nil
	case method == http.MethodPatch && p == base:
		for k, v := range in {
			switch k {
			case "pull_request_creation_policy":
				f.prPolicy = strp(v.(string))
			case "delete_branch_on_merge":
				f.deleteOnMerge = v.(bool)
			case "allow_merge_commit", "allow_squash_merge", "allow_rebase_merge":
				f.merges[k] = v.(bool)
			default:
				return nil, fmt.Errorf("patch field %s", k)
			}
		}
		return map[string]any{}, nil
	case strings.HasPrefix(p, base+"/rules/branches/") || strings.HasPrefix(p, base+"/rulesets/") || p == base+"/rulesets" || strings.HasPrefix(p, base+"/branches/"):
		return f.serveRules(method, u, in)
	case method == http.MethodGet && strings.HasPrefix(p, base+"/labels/"):
		if i := f.label(strings.TrimPrefix(p, base+"/labels/")); i >= 0 {
			return map[string]string{"name": f.labels[i]}, nil
		}
		return nil, httpErr(404, "Not Found")
	case method == http.MethodPost && p == base+"/labels":
		if f.label(in["name"].(string)) >= 0 {
			return nil, httpErr(422, "Validation Failed")
		}
		if in["color"] == "" || len(in["description"].(string)) > 100 {
			return nil, fmt.Errorf("label %v", in)
		}
		f.labels = append(f.labels, in["name"].(string))
		return map[string]any{}, nil
	case method == http.MethodPatch && strings.HasPrefix(p, base+"/labels/"):
		i := f.label(strings.TrimPrefix(p, base+"/labels/"))
		if i < 0 {
			return nil, httpErr(404, "Not Found")
		}
		f.labels[i] = in["new_name"].(string)
		return map[string]any{}, nil
	case method == http.MethodGet && strings.HasPrefix(p, base+"/contents/"):
		ref := u.Query().Get("ref")
		if ref == "" {
			ref = f.defaultBranch
		}
		sha, ok := f.refs[ref]
		if !ok {
			sha = ref
		}
		content, ok := f.commits[sha][strings.TrimPrefix(p, base+"/contents/")]
		if !ok {
			return nil, httpErr(404, "Not Found")
		}
		return map[string]string{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))}, nil
	case method == http.MethodGet && strings.HasPrefix(p, base+"/git/ref/heads/"):
		sha, ok := f.refs[strings.TrimPrefix(p, base+"/git/ref/heads/")]
		if !ok {
			return nil, httpErr(404, "Not Found")
		}
		return map[string]any{"object": map[string]string{"sha": sha}}, nil
	case method == http.MethodGet && strings.HasPrefix(p, base+"/git/commits/"):
		sha := strings.TrimPrefix(p, base+"/git/commits/")
		return map[string]any{"sha": sha, "tree": map[string]string{"sha": "tree-" + sha}, "parents": parentsJSON(f.parents[sha])}, nil
	case method == http.MethodPost && p == base+"/git/trees":
		files := map[string]string{}
		for k, v := range f.commits[strings.TrimPrefix(in["base_tree"].(string), "tree-")] {
			files[k] = v
		}
		for _, e := range in["tree"].([]any) {
			e := e.(map[string]any)
			if sha, ok := e["sha"]; ok && sha == nil {
				if _, ok := files[e["path"].(string)]; !ok {
					return nil, httpErr(422, "delete of a missing file")
				}
				delete(files, e["path"].(string))
				continue
			}
			files[e["path"].(string)] = e["content"].(string)
		}
		f.n++
		sha := fmt.Sprintf("t%d", f.n)
		f.commits["pending-"+sha] = files
		return map[string]string{"sha": sha}, nil
	case method == http.MethodPost && p == base+"/git/commits":
		if in["message"] != cleanupTitle {
			return nil, fmt.Errorf("message %v", in["message"])
		}
		f.n++
		sha := fmt.Sprintf("c%d", f.n)
		f.commits[sha] = f.commits["pending-"+in["tree"].(string)]
		f.parents[sha] = toStrings(in["parents"])
		return map[string]string{"sha": sha}, nil
	case method == http.MethodPost && p == base+"/git/refs":
		name := strings.TrimPrefix(in["ref"].(string), "refs/heads/")
		if _, ok := f.refs[name]; ok {
			return nil, httpErr(422, "Reference already exists")
		}
		f.refs[name] = in["sha"].(string)
		return map[string]any{}, nil
	case method == http.MethodPatch && strings.HasPrefix(p, base+"/git/refs/heads/"):
		f.refs[strings.TrimPrefix(p, base+"/git/refs/heads/")] = in["sha"].(string)
		return map[string]any{}, nil
	case method == http.MethodGet && p == base+"/pulls":
		head, ok := strings.CutPrefix(u.Query().Get("head"), "o:")
		if !ok {
			return nil, fmt.Errorf("query %v", u.Query())
		}
		out := []any{}
		for _, pr := range f.prs {
			if pr.state == "open" && pr.head == head {
				out = append(out, f.prJSON(pr))
			}
		}
		return out, nil
	case method == http.MethodGet && strings.HasPrefix(p, base+"/pulls/"):
		for _, pr := range f.prs {
			if p == fmt.Sprintf("%s/pulls/%d", base, pr.number) {
				return f.prJSON(pr), nil
			}
		}
		return nil, httpErr(404, "Not Found")
	case method == http.MethodPost && p == base+"/pulls":
		if in["title"] != cleanupTitle || in["head"] != CleanupBranch {
			return nil, fmt.Errorf("PR %v", in)
		}
		pr := &fakePR{number: 10 + len(f.prs), head: in["head"].(string), state: "open"}
		f.prs = append(f.prs, pr)
		return f.prJSON(pr), nil
	}
	return nil, fmt.Errorf("unexpected %s %s", method, p)
}

func (f *fakeGitHub) prJSON(pr *fakePR) map[string]any {
	return map[string]any{
		"number": pr.number, "html_url": fmt.Sprintf("https://github.com/%s/pull/%d", f.base()[6:], pr.number),
		"state": pr.state, "head": map[string]string{"ref": pr.head, "sha": f.refs[pr.head]},
	}
}

// stub puts the fake GitHub behind init, with the CI jobs of f as the search
// result. On its own it is an account without setup (see stubWorker).
func stub(t *testing.T, f *fakeGitHub) {
	t.Helper()
	oldClient, oldChecks := newClient, requiredChecks
	t.Cleanup(func() { newClient, requiredChecks = oldClient, oldChecks })
	newClient = func(host string) (Client, error) {
		if host != "github.com" {
			return nil, fmt.Errorf("host %q", host)
		}
		return f, nil
	}
	requiredChecks = func(_ context.Context, _ templates.RESTClient, repo, branch string) (templates.CheckNames, error) {
		if repo != "github.com/o/"+f.name || branch != f.defaultBranch {
			return templates.CheckNames{}, fmt.Errorf("checks of %s %s", repo, branch)
		}
		return f.ciChecks, nil
	}
}

type yes struct{}

func (yes) Confirm(op.Plan) (bool, error) { return true, nil }

func run(t *testing.T) (op.Plan, op.Result, error) {
	t.Helper()
	return op.Run(context.Background(), New(Params{Repo: "github.com/o/app"}), yes{})
}

// actions lists the changing items; allActions every item.
func actions(p op.Plan) []string { return names(p.Changes()) }

func allActions(p op.Plan) []string { return names(p.Steps) }

func names(steps []op.Step) []string {
	var out []string
	for _, s := range steps {
		out = append(out, s.Action+" "+s.Target)
	}
	return out
}

// withOldWorkflows is a fake GitHub whose default branch still has two old
// Nibfin workflow files.
func withOldWorkflows() *fakeGitHub {
	f := newFake("app")
	f.commits["c0"] = map[string]string{"README.md": "hi", issueP: "old issue", jobP: "old job"}
	return f
}

func TestInitLabels(t *testing.T) {
	f := newFake("app")
	f.labels = []string{"Scope", "pause", "shaped", "REQUEST"}
	stubWorker(t, f)
	o := New(Params{Repo: "github.com/o/app"})
	p, err := o.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range actions(p) {
		if strings.Contains(a, "label") {
			got = append(got, a)
		}
	}
	if !slices.Equal(got, []string{"rename label REQUEST", "rename label Scope", "create label delivered", "create label pending"}) {
		t.Errorf("label steps = %q", got)
	}
	// "pending" is created by someone else between Plan and Apply.
	f.labels = append(f.labels, "pending")
	if err := o.Apply(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	r, err := o.ReadBack(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r["labels"].([]string), []string{"request", "scope", "shaped", "delivered", "pause", "pending"}) || slices.Contains(f.labels, "Scope") || slices.Contains(f.labels, "REQUEST") {
		t.Errorf("labels = %v, %v", r["labels"], f.labels)
	}
}

func TestInitSettings(t *testing.T) {
	f := newFake("app")
	f.prPolicy = nil // not reported
	f.deleteOnMerge = false
	var patch map[string]any
	stubWorker(t, f)
	client := newClient
	newClient = func(host string) (Client, error) {
		c, err := client(host)
		return patchSpy{c, &patch}, err
	}
	p, r, err := run(t)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(actions(p), "set pull requests collaborators_only") || slices.Contains(actions(p), "set delete head branches false") {
		t.Errorf("plan = %q", actions(p))
	}
	// The merge methods differ too and go in the same PATCH.
	if len(patch) != 4 || patch["pull_request_creation_policy"] != policyCollab ||
		patch["allow_rebase_merge"] != true || patch["allow_squash_merge"] != false || patch["allow_merge_commit"] != false {
		t.Errorf("patch = %v", patch)
	}
	if r["deleteBranchOnMerge"] != false || r["pullRequestCreation"] != policyCollab {
		t.Errorf("result = %v", r)
	}

	// A repository that never reports the field reads back as not reported.
	f2 := newFake("app")
	stubWorker(t, f2)
	newClient = func(string) (Client, error) { return dropPolicy{f2}, nil }
	if _, r, err = run(t); err != nil || r["pullRequestCreation"] != "not reported by GitHub" {
		t.Errorf("unreported: %v, %v", r, err)
	}
}

// patchSpy records the repository PATCH body.
type patchSpy struct {
	Client
	body *map[string]any
}

func (s patchSpy) DoWithContext(ctx context.Context, method, p string, body io.Reader, response any) error {
	if method == http.MethodPatch && p == "repos/o/app" {
		b, _ := io.ReadAll(body)
		_ = json.Unmarshal(b, s.body)
		body = strings.NewReader(string(b))
	}
	return s.Client.DoWithContext(ctx, method, p, body, response)
}

// dropPolicy hides pull_request_creation_policy, as a GitHub that does not
// report it.
type dropPolicy struct{ *fakeGitHub }

func (d dropPolicy) DoWithContext(ctx context.Context, method, p string, body io.Reader, response any) error {
	if method != http.MethodGet || p != "repos/o/app" {
		return d.fakeGitHub.DoWithContext(ctx, method, p, body, response)
	}
	var m map[string]any
	if err := d.fakeGitHub.DoWithContext(ctx, method, p, body, &m); err != nil {
		return err
	}
	delete(m, "pull_request_creation_policy")
	b, _ := json.Marshal(m)
	return json.Unmarshal(b, response)
}

// Without the X-OAuth-Scopes header the scope cannot be checked: init goes on
// and says so.
func TestInitScopesUnread(t *testing.T) {
	f := withOldWorkflows()
	f.scopes = nil
	stubWorker(t, f)
	if _, r, err := run(t); err != nil || r["scopes"] != "unread" || r["cleanupPr"] == nil {
		t.Errorf("no header: %v, %v", r, err)
	}
	f = withOldWorkflows()
	stubWorker(t, f)
	if _, r, err := run(t); err != nil || r["scopes"] != nil {
		t.Errorf("with the header: %v, %v", r, err)
	}
}

func TestInitCleanupBranchWithoutPR(t *testing.T) {
	// A crash after the branch write: the rerun only opens the PR.
	f := withOldWorkflows()
	f.fail = map[string]error{"POST repos/o/app/pulls": httpErr(502, "boom")}
	f.persist = true
	stubWorker(t, f)
	if _, _, err := run(t); op.Code(err) != op.CodeRepoWriteFailed {
		t.Fatalf("first: %v", err)
	}
	f.fail, f.persist = map[string]error{}, false
	head := f.refs[CleanupBranch]
	p, r, err := run(t)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(actions(p), "write branch "+CleanupBranch) || !slices.Contains(actions(p), "open PR "+CleanupBranch+" into main") || f.refs[CleanupBranch] != head || r["cleanupPr"] == nil {
		t.Errorf("rerun plan = %q, result %v", actions(p), r)
	}
}

func TestInitCleanupLeftoverBranchOnAnOlderHead(t *testing.T) {
	// A branch deleting the files is left from an earlier run (here a crash
	// before the PR); then the default branch moves on. The rerun rewrites
	// the branch as one commit on the current head, then opens the PR.
	f := withOldWorkflows()
	f.fail = map[string]error{"POST repos/o/app/pulls": httpErr(502, "boom")}
	f.persist = true
	stubWorker(t, f)
	if _, _, err := run(t); op.Code(err) != op.CodeRepoWriteFailed {
		t.Fatalf("first: %v", err)
	}
	f.fail, f.persist = map[string]error{}, false
	old := f.refs[CleanupBranch]
	f.commits["c9"] = f.commits["c0"]
	f.refs["main"] = "c9"
	f.calls = nil
	p, _, err := run(t)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(actions(p), "write branch "+CleanupBranch) || !slices.Contains(actions(p), "open PR "+CleanupBranch+" into main") {
		t.Errorf("rerun plan = %q", actions(p))
	}
	for _, s := range p.Steps {
		if s.Action == "write branch" && (s.Current != "differs" || s.Detail != "replaces earlier contents of that branch") {
			t.Errorf("branch step %+v", s)
		}
	}
	head := f.refs[CleanupBranch]
	if head == old || !slices.Equal(f.parents[head], []string{"c9"}) || !maps.Equal(f.commits[head], f.commits[old]) {
		t.Errorf("branch %s with parents %v", head, f.parents[head])
	}
	if !slices.Contains(f.writes(), "PATCH repos/o/app/git/refs/heads/"+CleanupBranch) || len(f.prs) != 1 || f.prJSON(f.prs[0])["head"].(map[string]string)["sha"] != head {
		t.Errorf("writes %q, PRs %+v", f.writes(), f.prs)
	}
}

// parentsJSON is a commit object's parents as GitHub returns them.
func parentsJSON(shas []string) []any {
	out := []any{}
	for _, s := range shas {
		out = append(out, map[string]string{"sha": s})
	}
	return out
}

// toStrings converts a decoded JSON array of strings.
func toStrings(v any) []string {
	var out []string
	a, _ := v.([]any)
	for _, s := range a {
		str, _ := s.(string)
		out = append(out, str)
	}
	return out
}

// A refused write names the workflow scope; a branch someone pushed to after
// the write does not read back as applied.
func TestInitCleanupWriteAndReadBackFailures(t *testing.T) {
	f := withOldWorkflows()
	f.fail = map[string]error{"POST repos/o/app/git/trees": httpErr(404, "Not Found")}
	stubWorker(t, f)
	if _, _, err := run(t); op.Code(err) != op.CodeRepoWriteFailed || !strings.Contains(err.Error(), workflowpr.ScopeHint) || f.refs[CleanupBranch] != "" {
		t.Errorf("refused tree: %v", err)
	}

	f = withOldWorkflows()
	stubWorker(t, f)
	o := New(Params{Repo: "github.com/o/app"})
	ctx := context.Background()
	p, err := o.Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Apply(ctx, p); err != nil {
		t.Fatal(err)
	}
	f.refs[CleanupBranch] = "c0"
	r, err := o.ReadBack(ctx, p)
	if op.Code(err) != op.CodeRepoWriteFailed || itemChecks(t, r)[workflowpr.PRItem].Confirmed {
		t.Errorf("moved branch: %v, %v", err, r)
	}
}
