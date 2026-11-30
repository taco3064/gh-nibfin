package initrepo

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/templates"
)

func rulesOf(rs map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, r := range rs["rules"].([]any) {
		m := r.(map[string]any)
		params, _ := m["parameters"].(map[string]any)
		if params == nil {
			params = map[string]any{}
		}
		out[m["type"].(string)] = params
	}
	return out
}

func rulesetWrites(f *fakeGitHub) []string {
	var out []string
	for _, w := range f.writes() {
		if strings.Contains(w, "rulesets") || strings.Contains(w, "protection") {
			out = append(out, w)
		}
	}
	return out
}

// rulesetSteps are the plan's ruleset items, in order.
func rulesetSteps(p op.Plan) []op.Step {
	var out []op.Step
	for _, s := range p.Steps {
		if strings.HasPrefix(s.ID, "ruleset:") {
			out = append(out, s)
		}
	}
	return out
}

var ruleItems = []string{rulesetPRItem, rulesetStaleItem, rulesetThreadItem, rulesetChecksItem, rulesetNoForceItem, rulesetDeleteItem}

// wantRuleItems checks the ruleset items of p: their ids and actions in
// order, all with target, and which of them change.
func wantRuleItems(t *testing.T, p op.Plan, target string, actions []string, changing ...string) {
	t.Helper()
	steps := rulesetSteps(p)
	if len(steps) != len(ruleItems) {
		t.Fatalf("ruleset items = %+v", steps)
	}
	for k, s := range steps {
		change := slices.Contains(changing, s.ID)
		if s.ID != ruleItems[k] || s.Action != actions[k] || s.Target != target || s.NoChange == change || s.Next != "present" && s.ID != rulesetChecksItem {
			t.Errorf("item %d = %+v", k, s)
		}
		if change && s.Current != "absent" || !change && s.Current != "present" && s.ID != rulesetChecksItem {
			t.Errorf("item %s current = %q", s.ID, s.Current)
		}
	}
}

// ruleChecks are the read-back items of the ruleset rules.
func ruleChecks(t *testing.T, r op.Result) map[string]op.Check {
	t.Helper()
	out := map[string]op.Check{}
	for id, c := range itemChecks(t, r) {
		if strings.HasPrefix(id, "ruleset:") {
			out[id] = c
		}
	}
	return out
}

func wantAllConfirmed(t *testing.T, r op.Result) {
	t.Helper()
	checks := ruleChecks(t, r)
	if len(checks) != len(ruleItems) {
		t.Errorf("ruleset checks = %+v", checks)
	}
	for _, id := range ruleItems {
		if c := checks[id]; !c.Confirmed || c.State != "present" {
			t.Errorf("%s check = %+v", id, c)
		}
	}
}

func baseActions(checks string) []string {
	return []string{"require pull request (0 approvals)", "dismiss stale approvals on push", "require all conversations resolved",
		"require status check " + checks, "block force push", "block deletion"}
}

func TestInitRulesetCreate(t *testing.T) {
	f := newFake("app")
	f.ciChecks.Checks = append(f.ciChecks.Checks, templates.RequiredCheck{Context: "verify (ubuntu-latest)", IntegrationID: 15368})
	stub(t, f, execRunners())
	var events []string
	ctx := op.WithProgress(context.Background(), func(e op.Event) { events = append(events, e.Phase+" "+e.ID) })
	p, r, err := op.Run(ctx, New(op.RepoParams{Repo: "github.com/o/app"}), yes{})
	if err != nil {
		t.Fatal(err)
	}
	// One item per rule, each saying the ruleset is new; the status check
	// item names the CI jobs.
	wantRuleItems(t, p, "ruleset "+rulesetName, baseActions("CI, verify (ubuntu-latest)"), ruleItems...)
	for _, s := range rulesetSteps(p) {
		if s.Detail != "created as a new ruleset" {
			t.Errorf("%s detail = %q", s.ID, s.Detail)
		}
	}
	// Right after the up-to-date items.
	if i := slices.IndexFunc(p.Steps, func(s op.Step) bool { return s.ID == rulesetPRItem }); i < 1 || p.Steps[i-1].ID != upToDateItem {
		t.Errorf("order = %q", allActions(p))
	}
	// One write: every rule item starts before any is done.
	lastStart, firstDone := -1, len(events)
	for k, e := range events {
		if strings.HasPrefix(e, "started ruleset:") {
			lastStart = k
		}
		if strings.HasPrefix(e, "done ruleset:") && k < firstDone {
			firstDone = k
		}
	}
	for _, id := range ruleItems {
		if !slices.Contains(events, "started "+id) || !slices.Contains(events, "done "+id) {
			t.Errorf("%s has no progress: %q", id, events)
		}
	}
	if lastStart > firstDone {
		t.Errorf("events = %q", events)
	}
	if f.rulesetPOSTs != 1 || len(f.rulesets) != 1 {
		t.Fatalf("POSTs %d, rulesets %v", f.rulesetPOSTs, f.rulesets)
	}
	var rs map[string]any
	for _, x := range f.rulesets {
		rs = x
	}
	if rs["name"] != rulesetName || rs["target"] != "branch" || rs["enforcement"] != "active" || len(rs["bypass_actors"].([]any)) != 0 ||
		!reflect.DeepEqual(rs["conditions"], map[string]any{"ref_name": map[string]any{"include": []any{"~DEFAULT_BRANCH"}, "exclude": []any{}}}) {
		t.Errorf("ruleset = %v", rs)
	}
	want := map[string]map[string]any{
		rulePR: {"required_approving_review_count": 0.0, paramStale: true, "require_code_owner_review": false, "require_last_push_approval": false,
			paramThread: true, "allowed_merge_methods": []any{"merge", "squash", "rebase"}},
		ruleStatus: {strictParam: false, "do_not_enforce_on_create": false, paramChecks: []any{
			map[string]any{"context": "CI", "integration_id": 15368.0}, map[string]any{"context": "verify (ubuntu-latest)", "integration_id": 15368.0}}},
		ruleNoForce: {},
		ruleDelete:  {},
	}
	if got := rulesOf(rs); !reflect.DeepEqual(got, want) {
		t.Errorf("rules = %v\nwant %v", got, want)
	}
	wantAllConfirmed(t, r)
	res := r["ruleset"].(map[string]any)
	if res["name"] != rulesetName || res["url"] != "https://github.com/o/app/settings/rules/900" ||
		!slices.Equal(res["requiredChecks"].([]string), []string{"CI", "verify (ubuntu-latest)"}) || len(res["rules"].([]string)) != 4 {
		t.Errorf("result = %v", res)
	}
	if len(p.Notes) != 1 {
		t.Errorf("notes = %q", p.Notes)
	}

	// Run again: everything is present.
	p, r, err = run(t)
	if err != nil || f.rulesetPOSTs != 1 || f.rulesetPUTs != 0 {
		t.Errorf("rerun: %v, POSTs %d, PUTs %d", err, f.rulesetPOSTs, f.rulesetPUTs)
	}
	wantRuleItems(t, p, "ruleset "+rulesetName, baseActions("CI, verify (ubuntu-latest)"))
	wantAllConfirmed(t, r)
}

func TestInitRulesetComplete(t *testing.T) {
	f := newFake("app")
	// Ruleset 7 requires up to date, one approval, rebase only and CI, and
	// restricts deletion; ruleset 9 applies too but has a higher id.
	f.rulesets[7] = repoRuleset(true)
	f.rulesets[9] = clone(map[string]any{"name": "later", "target": "branch", "enforcement": "active", "source_type": sourceRepo, "source": "o/app",
		"bypass_actors": []any{}, "rules": []any{map[string]any{"type": "creation"}}})
	f.ciChecks.Checks = append(f.ciChecks.Checks, templates.RequiredCheck{Context: "verify (ubuntu-latest)", IntegrationID: 15368}, templates.RequiredCheck{Context: "lint"})
	stub(t, f, execRunners())
	o := New(op.RepoParams{Repo: "github.com/o/app"})
	ctx := context.Background()
	p, err := o.Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The pull request rule and deletion are there; its two settings, two
	// of the three checks and force push are added to ruleset 7.
	actions := baseActions("CI, verify (ubuntu-latest), lint")
	wantRuleItems(t, p, "ruleset main rules", actions, rulesetStaleItem, rulesetThreadItem, rulesetChecksItem, rulesetNoForceItem)
	for _, s := range rulesetSteps(p) {
		want := ""
		switch s.ID {
		case rulesetChecksItem:
			want = "add verify (ubuntu-latest), lint; added to the existing ruleset"
		case rulesetStaleItem, rulesetThreadItem, rulesetNoForceItem:
			want = "added to the existing ruleset"
		}
		if s.Detail != want {
			t.Errorf("%s detail = %q, want %q", s.ID, s.Detail, want)
		}
	}
	before := clone(f.rulesets[7])
	later := clone(f.rulesets[9])
	if err := o.Apply(ctx, p); err != nil {
		t.Fatal(err)
	}
	r, err := o.ReadBack(ctx, p)
	if err != nil {
		t.Fatalf("read-back: %v", err)
	}
	// Up to date off, then only the missing parts added.
	want := before
	rules := want["rules"].([]any)
	pr := rules[1].(map[string]any)["parameters"].(map[string]any)
	pr[paramStale], pr[paramThread] = true, true
	sc := rules[2].(map[string]any)["parameters"].(map[string]any)
	sc[strictParam] = false
	sc[paramChecks] = append(sc[paramChecks].([]any), map[string]any{"context": "verify (ubuntu-latest)", "integration_id": 15368.0}, map[string]any{"context": "lint"})
	want["rules"] = append(rules, map[string]any{"type": ruleNoForce})
	if got := f.rulesets[7]; !reflect.DeepEqual(got, want) {
		t.Errorf("ruleset = %v\nwant %v", got, want)
	}
	if !reflect.DeepEqual(f.rulesets[9], later) || f.rulesetPUTs != 2 || f.rulesetPOSTs != 0 {
		t.Errorf("PUTs %d, POSTs %d, ruleset 9 %v", f.rulesetPUTs, f.rulesetPOSTs, f.rulesets[9])
	}
	wantAllConfirmed(t, r)
	// The up-to-date read-back accepts what the ruleset items added.
	if c := itemChecks(t, r)[rulesetItem(7)]; !c.Confirmed || c.State != "off" {
		t.Errorf("up-to-date check = %+v", c)
	}

	// Everything present: no change, no write.
	p, _, err = run(t)
	if err != nil || f.rulesetPUTs != 2 {
		t.Errorf("rerun: %v, PUTs %d", err, f.rulesetPUTs)
	}
	wantRuleItems(t, p, "ruleset main rules", actions)
}

func TestInitRulesetCompleteMissingRule(t *testing.T) {
	// A ruleset without a pull_request or required_status_checks rule gets
	// them whole, with Nibfin's parameters.
	f := newFake("app")
	f.rulesets[4] = clone(map[string]any{"name": "basic", "target": "branch", "enforcement": "active", "source_type": sourceRepo, "source": "o/app",
		"bypass_actors": []any{}, "rules": []any{map[string]any{"type": ruleNoForce}, map[string]any{"type": ruleDelete}}})
	stub(t, f, execRunners())
	p, r, err := run(t)
	if err != nil {
		t.Fatal(err)
	}
	// The one pull request rule gives three items.
	wantRuleItems(t, p, "ruleset basic", baseActions("CI"), rulesetPRItem, rulesetStaleItem, rulesetThreadItem, rulesetChecksItem)
	wantAllConfirmed(t, r)
	got := rulesOf(f.rulesets[4])
	if len(got) != 4 || got[rulePR][paramThread] != true || got[rulePR]["required_approving_review_count"] != 0.0 ||
		got[ruleStatus][strictParam] != false || len(got[ruleStatus][paramChecks].([]any)) != 1 || f.rulesetPOSTs != 0 || f.rulesetPUTs != 1 {
		t.Errorf("rules = %v", got)
	}
}

func TestInitRulesetInherited(t *testing.T) {
	f := newFake("app")
	org := protected(repoRuleset(false))
	org["source_type"], org["source"], org["name"] = "Organization", "o", "org rules"
	f.rulesets[3] = org
	stub(t, f, execRunners())
	p, r, err := run(t)
	if err != nil {
		t.Fatal(err)
	}
	wantRuleItems(t, p, "ruleset default branch", baseActions("CI"))
	if w := rulesetWrites(f); len(w) != 0 {
		t.Errorf("writes = %q", w)
	}
	wantAllConfirmed(t, r)
}

func TestInitRulesetNoChecks(t *testing.T) {
	f := newFake("app")
	f.ciChecks = templates.CheckNames{Skipped: []templates.SkippedWorkflow{
		{Name: "Docs", Path: ".github/workflows/docs.yml", Reason: templates.SkipFiltered},
		{Name: "CI", Path: ".github/workflows/ci.yml", Reason: templates.SkipNoRun},
	}}
	stub(t, f, execRunners())
	p, r, err := run(t)
	if err != nil {
		t.Fatal(err)
	}
	// The status check item says none is added and to set it; the other
	// rules are created.
	steps := rulesetSteps(p)
	if len(steps) != len(ruleItems) {
		t.Fatalf("items = %+v", steps)
	}
	s := steps[3]
	if s.ID != rulesetChecksItem || !s.NoChange || s.Action != noCIAction || s.Current != noCIState ||
		s.Detail != "no CI job was found, so none is added; set the required status check yourself at https://github.com/o/app/settings/rules" {
		t.Errorf("status check item = %+v", s)
	}
	for _, x := range slices.Delete(slices.Clone(steps), 3, 4) {
		if x.NoChange || x.Detail != "created as a new ruleset" {
			t.Errorf("item = %+v", x)
		}
	}
	var rs map[string]any
	for _, x := range f.rulesets {
		rs = x
	}
	if got := rulesOf(rs); len(got) != 3 || got[ruleStatus] != nil {
		t.Errorf("rules = %v", got)
	}
	wantNotes := []string{
		"no CI job of github.com/o/app that runs on every pull request was found, so the ruleset requires no status checks and Nibfin merges without waiting for CI; run gh nibfin init again after CI has run on a pull request, or add the checks at https://github.com/o/app/settings/rules",
		"workflow Docs (.github/workflows/docs.yml) is not a required check: it does not run on every pull request",
		"workflow CI (.github/workflows/ci.yml) is not a required check: no run on a pull request yet; run gh nibfin init again after it has run on one",
	}
	for _, n := range wantNotes {
		if !slices.Contains(p.Notes, n) || !slices.Contains(r[op.ResultNotes].([]string), n) {
			t.Errorf("note missing: %q in %q", n, p.Notes)
		}
	}
	// The read-back says it too.
	checks := ruleChecks(t, r)
	if c := checks[rulesetChecksItem]; !c.Confirmed || c.Action != noCIAction ||
		c.State != "not set: no CI job found, set the required status check yourself at https://github.com/o/app/settings/rules/900" {
		t.Errorf("status check = %+v", c)
	}
	for _, id := range ruleItems {
		if c := checks[id]; id != rulesetChecksItem && (!c.Confirmed || c.State != "present") {
			t.Errorf("%s = %+v", id, c)
		}
	}

	// A status check the user set themselves: no note that none was found,
	// and the item names it.
	f = newFake("app")
	f.ciChecks = templates.CheckNames{}
	f.rulesets[7] = protected(repoRuleset(false))
	stub(t, f, execRunners())
	p, r, err = run(t)
	if err != nil || len(p.Notes) != 1 {
		t.Errorf("own checks: %v, %q", err, p.Notes)
	}
	wantRuleItems(t, p, "ruleset main rules", baseActions("CI"))
	wantAllConfirmed(t, r)
}

func TestInitRulesetNoPlan(t *testing.T) {
	f := newFake("app")
	f.private = true
	f.fail = map[string]error{"GET repos/o/app/rules/branches/main": httpErr(403, "Upgrade to GitHub Pro or make this repository public to enable this feature.")}
	f.persist = true
	stub(t, f, execRunners())
	p, r, err := run(t)
	if err != nil {
		t.Fatal(err)
	}
	// One item instead of the rules, saying why there is no ruleset.
	steps := rulesetSteps(p)
	if len(steps) != 1 || steps[0].ID != rulesetNoPlanItem || !steps[0].NoChange || steps[0].Action != "no ruleset created" ||
		steps[0].Target != "default branch" || steps[0].Current != noPlanState ||
		!strings.Contains(steps[0].Detail, "does not support rulesets") || !strings.Contains(steps[0].Detail, "no classic branch protection") {
		t.Errorf("items = %+v", steps)
	}
	if w := rulesetWrites(f); len(w) != 0 {
		t.Errorf("writes = %q", w)
	}
	note := "the plan of the private repository github.com/o/app has no rulesets (GitHub answers 403), so init creates no ruleset and no branch protection, and Nibfin reviews and merges without waiting for CI; upgrade the plan or make the repository public, then run gh nibfin init again"
	if !slices.Contains(p.Notes, note) || !slices.Contains(r[op.ResultNotes].([]string), note) {
		t.Errorf("notes = %q", p.Notes)
	}
	checks := ruleChecks(t, r)
	if c := checks[rulesetNoPlanItem]; len(checks) != 1 || !c.Confirmed || c.Action != "no ruleset created" ||
		!strings.Contains(c.State, "does not support rulesets") || !strings.Contains(c.State, "no classic branch protection") {
		t.Errorf("checks = %+v", checks)
	}
	// Every other item completes.
	for id, c := range itemChecks(t, r) {
		if !c.Confirmed {
			t.Errorf("%s: %+v", id, c)
		}
	}
	if res := r["ruleset"].(map[string]any); res["available"] != false {
		t.Errorf("result = %v", res)
	}
}

func TestInitRulesetIncomplete(t *testing.T) {
	f := newFake("app")
	f.rulesets[7] = repoRuleset(false)
	delete(f.rulesets[7], "bypass_actors")
	before := clone(f.rulesets[7])
	stub(t, f, execRunners())
	_, _, err := run(t)
	if op.Code(err) != op.CodeRepoUnreadable || !strings.Contains(err.Error(), "https://github.com/o/app/settings/rules/7") {
		t.Errorf("err = %v", err)
	}
	if f.rulesetPUTs != 0 || !reflect.DeepEqual(f.rulesets[7], before) {
		t.Errorf("PUTs %d", f.rulesetPUTs)
	}
}

// createdThen422 creates the ruleset and answers 422, like a retried POST
// whose first attempt succeeded.
type createdThen422 struct{ *fakeGitHub }

func (c createdThen422) DoWithContext(ctx context.Context, method, p string, body io.Reader, response any) error {
	if method == http.MethodPost && p == c.base()+"/rulesets" {
		if err := c.fakeGitHub.DoWithContext(ctx, method, p, body, nil); err != nil {
			return err
		}
		return httpErr(422, "Validation Failed")
	}
	return c.fakeGitHub.DoWithContext(ctx, method, p, body, response)
}

func TestInitRulesetCreateConflict(t *testing.T) {
	f := newFake("app")
	stub(t, f, execRunners())
	newClient = func(string) (Client, error) { return createdThen422{f}, nil }
	if _, r, err := run(t); err != nil || !ruleChecks(t, r)[rulesetPRItem].Confirmed {
		t.Errorf("422 then satisfied: %v", err)
	}

	// A 422 with the rules still missing fails.
	f = newFake("app")
	f.fail = map[string]error{"POST repos/o/app/rulesets": httpErr(422, "Validation Failed")}
	stub(t, f, execRunners())
	if _, _, err := run(t); op.Code(err) != op.CodeGitHubAPIFailed || !strings.Contains(err.Error(), "https://github.com/o/app/settings/rules") {
		t.Errorf("422 unsatisfied: %v", err)
	}

	// Created meanwhile: nothing is written.
	f = newFake("app")
	stub(t, f, execRunners())
	o := New(op.RepoParams{Repo: "github.com/o/app"})
	ctx := context.Background()
	p, err := o.Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.rulesets[5] = protected(repoRuleset(false))
	if err := o.Apply(ctx, p); err != nil {
		t.Fatal(err)
	}
	if f.rulesetPOSTs != 0 || f.rulesetPUTs != 0 {
		t.Errorf("POSTs %d, PUTs %d", f.rulesetPOSTs, f.rulesetPUTs)
	}
}

func TestInitRulesetReadBack(t *testing.T) {
	f := newFake("app")
	stub(t, f, execRunners())
	o := New(op.RepoParams{Repo: "github.com/o/app"})
	ctx := context.Background()
	p, err := o.Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Apply(ctx, p); err != nil {
		t.Fatal(err)
	}
	// Someone removes the force push rule: only that item is not confirmed.
	for id, rs := range f.rulesets {
		var kept []any
		for _, x := range rs["rules"].([]any) {
			if x.(map[string]any)["type"] != ruleNoForce {
				kept = append(kept, x)
			}
		}
		rs["rules"] = kept
		f.rulesets[id] = rs
	}
	r, err := o.ReadBack(ctx, p)
	if op.Code(err) != op.CodeNotApplied || !strings.Contains(err.Error(), "the default branch lacks: block force pushes") {
		t.Errorf("err = %v", err)
	}
	for id, c := range ruleChecks(t, r) {
		if id == rulesetNoForceItem {
			if c.Confirmed || c.State != "absent" || c.Reason != "the default branch lacks: block force push" {
				t.Errorf("force push check = %+v", c)
			}
		} else if !c.Confirmed || c.State != "present" {
			t.Errorf("%s = %+v", id, c)
		}
	}

	// Without the pull request rule, its three items are not confirmed; a
	// missing status check names the check.
	for id, rs := range f.rulesets {
		rs["rules"] = []any{map[string]any{"type": ruleDelete}}
		f.rulesets[id] = rs
	}
	r, _ = o.ReadBack(ctx, p)
	checks := ruleChecks(t, r)
	for _, id := range []string{rulesetPRItem, rulesetStaleItem, rulesetThreadItem, rulesetChecksItem, rulesetNoForceItem} {
		if checks[id].Confirmed {
			t.Errorf("%s = %+v", id, checks[id])
		}
	}
	if c := checks[rulesetChecksItem]; c.Reason != "the default branch lacks: require status check CI" {
		t.Errorf("status check = %+v", c)
	}
	if c := checks[rulesetDeleteItem]; !c.Confirmed {
		t.Errorf("deletion = %+v", c)
	}
}
