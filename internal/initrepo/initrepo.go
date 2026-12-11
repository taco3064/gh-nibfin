// Package initrepo is the init operation of the shared operation layer.
//
// It registers the current gh user in a repository on github.com that the
// Nibfin App covers, with the shared Nibfin Worker, and applies the repository
// settings Nibfin relies on when the user is its admin, writing no file,
// Secret or variable and installing no station; a station already on this
// machine starts serving the repository's installation, and old Nibfin
// workflow files on the default branch get one PR that deletes them (Proposal
// R5.35–R5.37, R5.87). Where the App does not cover the repository it stops
// before any write.
//
// It lives outside internal/op because templates imports op for its error
// codes.
package initrepo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/templates"
	"github.com/taco3064/gh-nibfin/internal/workflowpr"
)

// Branch is the branch older versions of init opened a PR from to add the
// Nibfin workflows; init asks to close one that is still open.
const Branch = "nibfin/init"

// Client is the part of go-gh's api.RESTClient init uses. It carries the
// current gh login; the token never leaves it.
type Client interface {
	templates.RESTClient
	RequestWithContext(ctx context.Context, method, path string, body io.Reader) (*http.Response, error)
}

// Tests replace these.
var (
	newClient = func(host string) (Client, error) {
		return api.NewRESTClient(api.ClientOptions{Host: host, Transport: ghretry.Transport(nil)})
	}
	// requiredChecks finds the CI jobs the default branch ruleset requires.
	requiredChecks = templates.RequiredChecks
)

const (
	policyCollab = "collaborators_only"
	issuesManual = "Issues → Creation allowed by: Collaborators only (GitHub has no API for it)"
)

// labels are the labels Nibfin uses, with the colour and description a new
// one gets. An existing label keeps its own.
var labels = []struct{ name, color, description string }{
	{"request", "c5def5", "Nibfin: plan Issues from this request"},
	{"scope", "1d76db", "Nibfin works on this Issue"},
	{"shaped", "0e8a16", "Nibfin: the Issue has an approved Shape"},
	{"delivered", "5319e7", "Nibfin: the Issue's work is delivered"},
	{"pause", "fbca04", "Nibfin: paused until resumed"},
	{"pending", "d93f0b", "Nibfin: waiting for a person"},
}

// Params are the inputs of init. The CLI and the Dashboard set one of
// Terminal and Interact, through which init authorizes the Nibfin App when it
// has no usable token. Neither is serialised.
type Params struct {
	Repo     string        `json:"repo"`
	Terminal *op.Terminal  `json:"-"`
	Interact op.Interactor `json:"-"`
}

// New is the entry point of init.
func New(p Params) op.Operation { return &initRepo{p: p} }

type repoInfo struct {
	ID            int64   `json:"id"`
	FullName      string  `json:"full_name"`
	DefaultBranch string  `json:"default_branch"`
	Private       bool    `json:"private"`
	Visibility    string  `json:"visibility"`
	PRPolicy      *string `json:"pull_request_creation_policy"`
	DeleteOnMerge bool    `json:"delete_branch_on_merge"`
	// The merge methods; nil when GitHub does not report one.
	AllowRebase *bool `json:"allow_rebase_merge"`
	AllowSquash *bool `json:"allow_squash_merge"`
	AllowMerge  *bool `json:"allow_merge_commit"`
	Permissions struct {
		Admin bool `json:"admin"`
	} `json:"permissions"`
}

type labelPlan struct {
	name  string
	found string // the existing name when it differs in case
	color string
	desc  string
	ok    bool // present as it is
}

// initRepo keeps what Plan read for Apply and ReadBack on the same value.
type initRepo struct {
	p Params

	// wk is what Plan read about the Worker, the registration and the old
	// workflow files.
	wk *workerPath

	planned    bool
	repo       workflowpr.Repo
	client     Client
	host       string
	info       repoInfo
	scopesRead bool

	labels   []labelPlan
	settings map[string]any

	// The up-to-date requirement on the default branch.
	upToDate upToDatePlan
	// The ruleset on the default branch Nibfin relies on.
	ruleset rulesetPlan
}

// apiErr is a failed GitHub request; a coded cause keeps its code.
func apiErr(what string, err error) error {
	return op.Wrap(op.CodeGitHubAPIFailed, fmt.Errorf("%s: %w", what, err))
}

func (i *initRepo) get(ctx context.Context, p string, out any) error {
	return i.client.DoWithContext(ctx, http.MethodGet, p, nil, out)
}

func (i *initRepo) send(ctx context.Context, method, p string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return i.client.DoWithContext(ctx, method, p, bytes.NewReader(b), out)
}

func (i *initRepo) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "init", Repo: i.p.Repo, Steps: []op.Step{}}
	*i = initRepo{p: i.p}
	if err := i.connect(); err != nil {
		return plan, err
	}
	op.Checking(ctx, "repository "+i.p.Repo)
	if err := i.readRepo(ctx); err != nil {
		return plan, err
	}
	login, user, err := i.route(ctx)
	if err != nil {
		return plan, err
	}
	return i.planWorker(ctx, plan, login, user)
}

// The item IDs of the repository settings.
func labelItem(name string) string   { return "label:" + name }
func settingItem(name string) string { return "setting:" + name }

// manualNote is the step only the person can take, in the web UI.
func (i *initRepo) manualNote() string {
	return "set in the web UI " + i.settingsURL() + ": " + issuesManual
}

// notes are the plan's and the result's notes: the manual Issues setting,
// every inherited ruleset that requires branches to be up to date, and what
// the default branch ruleset could not cover (no CI job found, workflows not
// required, a plan without rulesets).
func (i *initRepo) notes() []string {
	out := append([]string{i.manualNote()}, i.upToDate.notes...)
	return append(out, i.ruleset.notes...)
}

// labelSteps are the label items, one per label, each no change when present.
func (i *initRepo) labelSteps() []op.Step {
	var steps []op.Step
	for _, l := range i.labels {
		steps = append(steps, labelStep(l))
	}
	return steps
}

func labelStep(l labelPlan) op.Step {
	switch {
	case l.ok:
		return op.Step{ID: labelItem(l.name), Action: "create label", Target: l.name, Detail: "already present", Current: "present", Next: "present", NoChange: true}
	case l.found != "":
		return op.Step{ID: labelItem(l.name), Action: "rename label", Target: l.found, Detail: "to " + l.name, Current: "named " + l.found, Next: "named " + l.name}
	}
	return op.Step{ID: labelItem(l.name), Action: "create label", Target: l.name, Detail: l.desc, Current: "absent", Next: "present"}
}

// settingSteps are the repository settings init writes in one PATCH.
func (i *initRepo) settingSteps() []op.Step {
	policy := "not reported by GitHub"
	detail := policy
	if i.info.PRPolicy != nil {
		policy, detail = *i.info.PRPolicy, "from "+*i.info.PRPolicy
	}
	_, change := i.settings["pull_request_creation_policy"]
	pr := op.Step{ID: settingItem("pull_request_creation_policy"), Action: "set pull requests", Target: policyCollab, Detail: detail, Current: policy, Next: policyCollab, NoChange: !change}
	if !change {
		pr.Detail = "already " + policyCollab
	}
	_, change = i.settings["delete_branch_on_merge"]
	del := op.Step{ID: settingItem("delete_branch_on_merge"), Action: "set delete head branches", Target: "false", Detail: "from true", Current: fmt.Sprint(i.info.DeleteOnMerge), Next: "false", NoChange: !change}
	if !change {
		del.Detail = "already false"
	}
	_, change = i.settings["allow_rebase_merge"]
	merge := op.Step{ID: settingItem("merge_method"), Action: "allow merge methods", Target: "rebase only", Current: mergeMethods(i.info), Next: "rebase", NoChange: !change}
	merge.Detail = "from " + merge.Current
	if !change {
		merge.Detail = "already rebase only"
	}
	return []op.Step{pr, del, merge}
}

// mergeMethods lists the merge methods the repository allows, as GitHub
// reports them.
func mergeMethods(info repoInfo) string {
	if info.AllowMerge == nil || info.AllowSquash == nil || info.AllowRebase == nil {
		return "not reported by GitHub"
	}
	m := allowedMerges(info)
	if len(m) == 0 {
		return "none"
	}
	return strings.Join(m, ", ")
}

// allowedMerges are the methods GitHub reports as allowed.
func allowedMerges(info repoInfo) []string {
	m := []string{}
	for _, x := range []struct {
		name string
		on   *bool
	}{{"merge", info.AllowMerge}, {"squash", info.AllowSquash}, {"rebase", info.AllowRebase}} {
		if x.on != nil && *x.on {
			m = append(m, x.name)
		}
	}
	return m
}

// rebaseOnly reports whether GitHub reports exactly rebase merge allowed.
func rebaseOnly(info repoInfo) bool {
	return info.AllowRebase != nil && *info.AllowRebase && info.AllowSquash != nil && !*info.AllowSquash &&
		info.AllowMerge != nil && !*info.AllowMerge
}

// connect parses HOST/OWNER/REPO and builds the client for HOST.
func (i *initRepo) connect() error {
	repo, host, err := workflowpr.NewRepo(i.p.Repo, func(host string) (templates.RESTClient, error) {
		c, err := newClient(host)
		i.client = c
		return c, err
	})
	if err != nil {
		return err
	}
	i.repo, i.host = repo, host
	return nil
}

func (i *initRepo) readRepo(ctx context.Context) error {
	var info repoInfo
	if err := i.get(ctx, i.repo.Base, &info); err != nil {
		return workflowpr.ReadErr("read the repository "+i.p.Repo, err)
	}
	if info.DefaultBranch == "" || info.FullName == "" {
		return op.Errorf(op.CodeRepoUnreadable, "read the repository %s: no default branch or name", i.p.Repo)
	}
	i.info = info
	return nil
}

// checkScope reads the scopes of the gh login from X-OAuth-Scopes. A login
// whose scopes GitHub does not report (a fine-grained token) continues.
func (i *initRepo) checkScope(ctx context.Context) error {
	resp, err := i.client.RequestWithContext(ctx, http.MethodGet, "user", nil)
	if err != nil {
		return apiErr("read the gh login of "+i.host, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	vals, ok := resp.Header[http.CanonicalHeaderKey("X-OAuth-Scopes")]
	if !ok {
		return nil
	}
	i.scopesRead = true
	for _, v := range vals {
		for _, s := range strings.Split(v, ",") {
			if strings.TrimSpace(s) == "workflow" {
				return nil
			}
		}
	}
	return op.Errorf(op.CodeScopeMissing, "the gh login of %s lacks the workflow scope; run gh auth refresh -s workflow", i.host)
}

// readLabel returns the label's name as GitHub has it, "" when missing.
func (i *initRepo) readLabel(ctx context.Context, name string) (string, error) {
	var got struct {
		Name string `json:"name"`
	}
	err := i.get(ctx, i.repo.Base+"/labels/"+url.PathEscape(name), &got)
	if workflowpr.IsStatus(err, http.StatusNotFound) {
		return "", nil
	}
	if err != nil {
		return "", apiErr("read the label "+name+" of "+i.p.Repo, err)
	}
	return got.Name, nil
}

func (i *initRepo) planLabels(ctx context.Context) error {
	for _, l := range labels {
		found, err := i.readLabel(ctx, l.name)
		if err != nil {
			return err
		}
		switch {
		case found == l.name:
			i.labels = append(i.labels, labelPlan{name: l.name, ok: true})
		case found == "":
			i.labels = append(i.labels, labelPlan{name: l.name, color: l.color, desc: l.description})
		default:
			i.labels = append(i.labels, labelPlan{name: l.name, found: found})
		}
	}
	return nil
}

func (i *initRepo) planSettings() {
	i.settings = map[string]any{}
	if i.info.PRPolicy == nil || *i.info.PRPolicy != policyCollab {
		i.settings["pull_request_creation_policy"] = policyCollab
	}
	if i.info.DeleteOnMerge {
		i.settings["delete_branch_on_merge"] = false
	}
	if !rebaseOnly(i.info) {
		i.settings["allow_rebase_merge"] = true
		i.settings["allow_squash_merge"] = false
		i.settings["allow_merge_commit"] = false
	}
}

func (i *initRepo) settingsURL() string {
	name := i.info.FullName
	if name == "" {
		name = i.repo.Owner + "/" + path.Base(i.p.Repo)
	}
	return "https://" + i.host + "/" + name + "/settings"
}

func (i *initRepo) Apply(ctx context.Context, _ op.Plan) error {
	if !i.planned {
		return op.Errorf(op.CodeInvalidArgument, "init: Apply needs a Plan on the same operation")
	}
	return i.applyWorker(ctx)
}

// applyRepoSettings writes the labels, the repository settings, the
// up-to-date requirement and the default branch ruleset, each only where
// the plan found it differing.
func (i *initRepo) applyRepoSettings(ctx context.Context) error {
	for _, l := range i.labels {
		if l.ok {
			continue
		}
		if err := op.Track(ctx, labelStep(l), func() error { return i.applyLabel(ctx, l) }); err != nil {
			return err
		}
	}
	if len(i.settings) > 0 {
		if err := op.TrackAll(ctx, op.Changes(i.settingSteps()), func() error {
			if err := i.send(ctx, http.MethodPatch, i.repo.Base, i.settings, nil); err != nil {
				return apiErr("update the settings of "+i.p.Repo, err)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if err := i.applyUpToDate(ctx); err != nil {
		return err
	}
	return i.applyRuleset(ctx)
}

func (i *initRepo) applyLabel(ctx context.Context, l labelPlan) error {
	if l.found != "" {
		if err := i.send(ctx, http.MethodPatch, i.repo.Base+"/labels/"+url.PathEscape(l.found), map[string]any{"new_name": l.name}, nil); err != nil {
			return apiErr("rename the label "+l.found+" of "+i.p.Repo+" to "+l.name, err)
		}
		return nil
	}
	err := i.send(ctx, http.MethodPost, i.repo.Base+"/labels", map[string]any{"name": l.name, "color": l.color, "description": l.desc}, nil)
	if workflowpr.IsStatus(err, http.StatusUnprocessableEntity) {
		// Created meanwhile: success when it now exists.
		if found, rerr := i.readLabel(ctx, l.name); rerr == nil && strings.EqualFold(found, l.name) {
			return nil
		}
	}
	if err != nil {
		return apiErr("create the label "+l.name+" of "+i.p.Repo, err)
	}
	return nil
}

// ReadBack reads every item back: the Worker, the registration and, for an
// admin, the repository settings and the cleanup PR. The items read so far are
// returned also with an error.
func (i *initRepo) ReadBack(ctx context.Context, _ op.Plan) (op.Result, error) {
	if !i.planned {
		return nil, op.Errorf(op.CodeInvalidArgument, "init: ReadBack needs a Plan and an Apply on the same operation")
	}
	return i.readBackWorker(ctx)
}

// readBackRepo reads the repository again and records its visibility, the
// manual Issues setting and unread scopes in r.
func (i *initRepo) readBackRepo(ctx context.Context, r op.Result) error {
	if err := i.readRepo(ctx); err != nil {
		return err
	}
	visibility := i.info.Visibility
	if visibility == "" {
		visibility = "public"
		if i.info.Private {
			visibility = "private"
		}
	}
	r["visibility"] = visibility
	r["manual"] = map[string]string{"url": i.settingsURL(), "instruction": issuesManual}
	if !i.scopesRead {
		r["scopes"] = "unread"
	}
	return nil
}

// readBackRepoSettings reads back the labels, the repository settings, the
// up-to-date requirement and the ruleset after readBackRepo. Differences go
// to notApplied.
func (i *initRepo) readBackRepoSettings(ctx context.Context, checks *op.Checks, r op.Result, notApplied *[]string) error {
	got := []string{}
	for _, l := range i.labels {
		s := labelStep(l)
		found, err := i.readLabel(ctx, l.name)
		if err != nil {
			return err
		}
		if found != l.name {
			*notApplied = append(*notApplied, "label "+l.name)
			state := "absent"
			if found != "" {
				state = "named " + found
			}
			checks.Set(s, false, state, "label "+l.name+" is "+state)
			continue
		}
		checks.Set(s, true, "present", "")
		got = append(got, found)
	}
	r["labels"] = got

	settings := i.settingSteps()
	if i.info.PRPolicy == nil {
		r["pullRequestCreation"] = "not reported by GitHub"
		checks.Set(settings[0], false, "not reported by GitHub", "GitHub does not report pull_request_creation_policy")
	} else {
		r["pullRequestCreation"] = *i.info.PRPolicy
		ok := *i.info.PRPolicy == policyCollab
		if !ok {
			*notApplied = append(*notApplied, "pull_request_creation_policy is "+*i.info.PRPolicy)
		}
		checks.Set(settings[0], ok, *i.info.PRPolicy, "pull_request_creation_policy is "+*i.info.PRPolicy)
	}
	r["deleteBranchOnMerge"] = i.info.DeleteOnMerge
	if i.info.DeleteOnMerge {
		*notApplied = append(*notApplied, "delete_branch_on_merge is true")
	}
	checks.Set(settings[1], !i.info.DeleteOnMerge, fmt.Sprint(i.info.DeleteOnMerge), "delete_branch_on_merge is true")
	r["mergeMethods"] = allowedMerges(i.info)
	merges := mergeMethods(i.info)
	if !rebaseOnly(i.info) {
		*notApplied = append(*notApplied, "merge methods are "+merges)
	}
	checks.Set(settings[2], rebaseOnly(i.info), merges, "merge methods are "+merges+", want rebase only")

	if err := i.readBackUpToDate(ctx, checks, r, notApplied); err != nil {
		return err
	}
	return i.readBackRuleset(ctx, checks, r, notApplied)
}
