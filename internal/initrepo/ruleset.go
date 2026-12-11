package initrepo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/templates"
	"github.com/taco3064/gh-nibfin/internal/workflowpr"
)

// Init makes sure the default branch has the protection Nibfin relies on, in
// one repository ruleset:
//
//   - a pull request before merging, with stale approvals dismissed on push and
//     every conversation resolved (any approval count holds, so it adds none);
//   - in traditional delivery mode only ("waitForCi": true in
//     .nibfin/settings.json on the default branch), the repository's CI jobs
//     as required status checks, without up to date;
//   - no force pushes;
//   - no deletion.
//
// A rule or setting counts as present when any active rule on the default
// branch provides it, inherited ones included. What is missing goes into the
// repository ruleset with the lowest id that applies to the branch, or into a
// new ruleset when there is none; nothing else in a ruleset changes and the
// allowed merge methods stay unrestricted, since the repository's own
// setting decides them. Each rule is its own item in the preview, the
// progress and the read-back. In the default after-merge mode init adds no
// required status check, since GitHub would keep every merge waiting on PR CI;
// checks already required stay, and the status check item says why none is
// added. In traditional mode init does not guess CI job names: when it finds
// none it requires no status checks, and its status check item and a note
// tell the user to set one. On a private repository whose plan has no
// rulesets it writes nothing, not even branch protection, and says so in one
// item and a note.

const (
	// rulesetName is the name of the ruleset init creates.
	rulesetName = "Nibfin protected default branch"
	rulePR      = "pull_request"
	ruleNoForce = "non_fast_forward"
	ruleDelete  = "deletion"
	paramStale  = "dismiss_stale_reviews_on_push"
	paramThread = "required_review_thread_resolution"
	paramChecks = "required_status_checks"
)

// missingRules are the parts of the wanted protection no active rule on the
// default branch provides.
type missingRules struct {
	pullRequest   bool // no pull_request rule at all
	stale, thread bool // settings of the pull_request rules there are
	checks        []templates.RequiredCheck
	noForce       bool
	deletion      bool
}

func (m missingRules) none() bool {
	return !m.pullRequest && !m.stale && !m.thread && len(m.checks) == 0 && !m.noForce && !m.deletion
}

// list names each missing part for the read-back summary of what the default
// branch lacks.
func (m missingRules) list() []string {
	var out []string
	if m.pullRequest {
		out = append(out, "require a pull request (0 approvals, dismiss stale approvals on push, require conversation resolution)")
	}
	if m.stale {
		out = append(out, "dismiss stale approvals on push")
	}
	if m.thread {
		out = append(out, "require conversation resolution before merging")
	}
	if len(m.checks) > 0 {
		out = append(out, "require status checks "+strings.Join(contextsOf(m.checks), ", "))
	}
	if m.noForce {
		out = append(out, "block force pushes")
	}
	if m.deletion {
		out = append(out, "restrict deletions")
	}
	return out
}

func contextsOf(checks []templates.RequiredCheck) []string {
	out := []string{}
	for _, c := range checks {
		out = append(out, c.Context)
	}
	return out
}

type prParams struct {
	Stale  bool `json:"dismiss_stale_reviews_on_push"`
	Thread bool `json:"required_review_thread_resolution"`
}

type checkParams struct {
	Checks []struct {
		Context string `json:"context"`
	} `json:"required_status_checks"`
}

// effective summarizes the active rules on the default branch.
type effective struct {
	pullRequest, stale, thread, noForce, deletion bool
	contexts                                      []string
	types                                         []string
}

func summarize(rules []branchRule) effective {
	var e effective
	for _, r := range rules {
		if !slices.Contains(e.types, r.Type) {
			e.types = append(e.types, r.Type)
		}
		switch r.Type {
		case rulePR:
			var p prParams
			_ = json.Unmarshal(r.Parameters, &p)
			e.pullRequest, e.stale, e.thread = true, e.stale || p.Stale, e.thread || p.Thread
		case ruleStatus:
			var p checkParams
			_ = json.Unmarshal(r.Parameters, &p)
			for _, c := range p.Checks {
				if !slices.Contains(e.contexts, c.Context) {
					e.contexts = append(e.contexts, c.Context)
				}
			}
		case ruleNoForce:
			e.noForce = true
		case ruleDelete:
			e.deletion = true
		}
	}
	return e
}

// missing is what of the wanted protection, with checks as the status
// checks, e lacks. Checks are matched by name.
func (e effective) missing(checks []templates.RequiredCheck) missingRules {
	m := missingRules{pullRequest: !e.pullRequest, stale: e.pullRequest && !e.stale, thread: e.pullRequest && !e.thread, noForce: !e.noForce, deletion: !e.deletion}
	for _, c := range checks {
		if !slices.Contains(e.contexts, c.Context) {
			m.checks = append(m.checks, c)
		}
	}
	return m
}

func rawJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func checkEntries(checks []templates.RequiredCheck) []json.RawMessage {
	var out []json.RawMessage
	for _, c := range checks {
		e := map[string]any{"context": c.Context}
		if c.IntegrationID != 0 {
			e["integration_id"] = c.IntegrationID
		}
		out = append(out, rawJSON(e))
	}
	return out
}

// newRule is a rule of the given type with the parameters of Nibfin's own
// rulesets.
func newRule(typ string, checks []templates.RequiredCheck) rule {
	r := rule{"type": rawJSON(typ)}
	switch typ {
	case rulePR:
		r["parameters"] = rawJSON(map[string]any{
			"required_approving_review_count": 0,
			paramStale:                        true,
			"require_code_owner_review":       false,
			"require_last_push_approval":      false,
			paramThread:                       true,
			"allowed_merge_methods":           []string{"merge", "squash", "rebase"},
		})
	case ruleStatus:
		r["parameters"] = rawJSON(map[string]any{
			strictParam:                false,
			"do_not_enforce_on_create": false,
			paramChecks:                checkEntries(checks),
		})
	}
	return r
}

// complete adds m to rules: a missing setting goes into the existing rule of
// its type, a missing check into the existing required_status_checks rule,
// and a rule of a type rules lacks is appended. Everything else is kept.
func complete(rules []rule, m missingRules) []rule {
	find := func(typ string) rule {
		for _, r := range rules {
			if r.typ() == typ {
				return r
			}
		}
		return nil
	}
	if m.pullRequest || m.stale || m.thread {
		if r := find(rulePR); r == nil {
			rules = append(rules, newRule(rulePR, nil))
		} else {
			p := r.params()
			if m.pullRequest || m.stale {
				p[paramStale] = rawJSON(true)
			}
			if m.pullRequest || m.thread {
				p[paramThread] = rawJSON(true)
			}
			r.setParams(p)
		}
	}
	if len(m.checks) > 0 {
		if r := find(ruleStatus); r == nil {
			rules = append(rules, newRule(ruleStatus, m.checks))
		} else {
			p := r.params()
			var have []map[string]json.RawMessage
			_ = json.Unmarshal(p[paramChecks], &have)
			var add []templates.RequiredCheck
			for _, c := range m.checks {
				if !slices.ContainsFunc(have, func(h map[string]json.RawMessage) bool {
					var name string
					_ = json.Unmarshal(h["context"], &name)
					return name == c.Context
				}) {
					add = append(add, c)
				}
			}
			entries := []json.RawMessage{}
			for _, h := range have {
				entries = append(entries, rawJSON(h))
			}
			p[paramChecks] = rawJSON(append(entries, checkEntries(add)...))
			r.setParams(p)
		}
	}
	for _, x := range []struct {
		typ  string
		miss bool
	}{{ruleNoForce, m.noForce}, {ruleDelete, m.deletion}} {
		if x.miss && find(x.typ) == nil {
			rules = append(rules, newRule(x.typ, nil))
		}
	}
	return rules
}

// rulesetPlan is the ruleset item as planned.
type rulesetPlan struct {
	noPlan bool // the plan of the private repository has no rulesets
	// afterMerge is the delivery mode that adds no status check; branch is
	// the default branch whose configuration decides the mode.
	afterMerge bool
	branch     string
	found      templates.CheckNames
	have       effective
	missing    missingRules
	// target is the repository ruleset that gets the missing parts; 0 when
	// init creates one.
	target    int64
	name, url string
	notes     []string
}

// The ids of the ruleset items: one per wanted rule, or the single item that
// says no ruleset is created on a plan without rulesets.
const (
	rulesetPRItem      = "ruleset:pull-request"
	rulesetStaleItem   = "ruleset:stale-approvals"
	rulesetThreadItem  = "ruleset:conversations"
	rulesetChecksItem  = "ruleset:status-checks"
	rulesetNoForceItem = "ruleset:force-push"
	rulesetDeleteItem  = "ruleset:deletion"
	rulesetNoPlanItem  = "ruleset:unavailable"
)

const (
	afterMergeAction = "no required status check added (after-merge mode)"
	afterMergeAbsent = "not added: after-merge mode"
	afterMergeKept   = "kept: after-merge mode, none added"

	noCIAction    = "no required status check"
	noCIState     = "not set"
	noPlanAction  = "no ruleset created"
	noPlanState   = "not supported"
	noPlanDetail  = "the plan of this repository does not support rulesets (GitHub answers 403); no classic branch protection is used instead"
	noPlanConfirm = "not created: the plan does not support rulesets, no classic branch protection used"
)

// rulesetRule is one wanted rule as a plan item; lacks says whether m is
// missing it.
type rulesetRule struct {
	id, action string
	lacks      func(m missingRules) bool
}

func (p rulesetPlan) rules() []rulesetRule {
	checks := "require status check " + strings.Join(p.contexts(), ", ")
	if p.afterMerge {
		checks = afterMergeAction
	}
	return []rulesetRule{
		{rulesetPRItem, "require pull request (0 approvals)", func(m missingRules) bool { return m.pullRequest }},
		{rulesetStaleItem, "dismiss stale approvals on push", func(m missingRules) bool { return m.pullRequest || m.stale }},
		{rulesetThreadItem, "require all conversations resolved", func(m missingRules) bool { return m.pullRequest || m.thread }},
		{rulesetChecksItem, checks, func(m missingRules) bool { return len(m.checks) > 0 }},
		{rulesetNoForceItem, "block force push", func(m missingRules) bool { return m.noForce }},
		{rulesetDeleteItem, "block deletion", func(m missingRules) bool { return m.deletion }},
	}
}

// contexts are the status checks the ruleset requires once complete: those
// already required on the default branch, then the CI jobs init adds.
func (p rulesetPlan) contexts() []string {
	out := slices.Clone(p.have.contexts)
	for _, c := range p.found.Checks {
		if !slices.Contains(out, c.Context) {
			out = append(out, c.Context)
		}
	}
	return out
}

// afterMergeDetail says why init adds no status check in after-merge mode.
// Checks required already are still enforced by GitHub, so only without any
// does it say that merges do not wait.
func (p rulesetPlan) afterMergeDetail() string {
	then := "merges do not wait for PR CI"
	if len(p.have.contexts) > 0 {
		then = "those already required are kept as they are"
	}
	return fmt.Sprintf("the repository uses after-merge delivery (no \"waitForCi\": true in %s on %s), so init adds no required status check; %s", configFile, p.branch, then)
}

// noCI is whether init found no CI job and none is required already, so the
// ruleset gets no required status check.
func (p rulesetPlan) noCI() bool { return len(p.found.Checks) == 0 && len(p.have.contexts) == 0 }

func (p rulesetPlan) noCIDetail() string {
	return "no CI job was found, so none is added; set the required status check yourself at " + p.url
}

// steps are the ruleset items, one per wanted rule in a fixed order: a rule
// already provided is no change, a missing one is written by the same single
// write as the others. On a plan without rulesets there is one item saying
// none is created.
func (p rulesetPlan) steps() []op.Step {
	if p.noPlan {
		return []op.Step{{ID: rulesetNoPlanItem, Action: noPlanAction, Target: "default branch", Detail: noPlanDetail, Current: noPlanState, Next: noPlanState, NoChange: true}}
	}
	target := "ruleset " + p.name
	where := "added to the existing ruleset"
	if p.target == 0 {
		where = "created as a new ruleset"
	}
	var out []op.Step
	for _, r := range p.rules() {
		s := op.Step{ID: r.id, Action: r.action, Target: target}
		switch {
		case r.id == rulesetChecksItem && p.afterMerge:
			state := noCIState
			if len(p.have.contexts) > 0 {
				state = "present"
			}
			s.Detail, s.Current, s.Next, s.NoChange = p.afterMergeDetail(), state, state, true
		case r.id == rulesetChecksItem && p.noCI():
			s.Action, s.Detail, s.Current, s.Next, s.NoChange = noCIAction, p.noCIDetail(), noCIState, noCIState, true
		case !r.lacks(p.missing):
			s.Current, s.Next, s.NoChange = "present", "present", true
		default:
			s.Current, s.Next, s.Detail = "absent", "present", where
			if r.id == rulesetChecksItem && len(p.missing.checks) < len(p.contexts()) {
				s.Detail = "add " + strings.Join(contextsOf(p.missing.checks), ", ") + "; " + where
			}
		}
		out = append(out, s)
	}
	return out
}

func (i *initRepo) rulesetsURL() string { return i.settingsURL() + "/rules" }

// planRuleset reads the rules on the default branch, the repository's
// delivery mode and, in traditional mode, its CI jobs, and chooses the
// ruleset that gets what is missing.
func (i *initRepo) planRuleset(ctx context.Context) (rulesetPlan, error) {
	p := rulesetPlan{name: "default branch", url: i.rulesetsURL(), branch: i.info.DefaultBranch}
	rules, noPlan, err := i.allBranchRules(ctx)
	if err != nil {
		return p, err
	}
	if noPlan {
		p.noPlan = true
		p.notes = []string{fmt.Sprintf("the plan of the private repository %s has no rulesets (GitHub answers 403), so init creates no ruleset and no branch protection, and Nibfin reviews and merges without waiting for CI; upgrade the plan or make the repository public, then run gh nibfin init again", i.p.Repo)}
		return p, nil
	}
	op.Checking(ctx, configFile)
	afterMerge, note, err := i.deliveryMode(ctx)
	if err != nil {
		return p, err
	}
	p.afterMerge = afterMerge
	if note != "" {
		p.notes = append(p.notes, note)
	}
	if !p.afterMerge {
		op.Checking(ctx, "CI jobs")
		if p.found, err = requiredChecks(ctx, i.client, i.p.Repo, i.info.DefaultBranch); err != nil {
			return p, err
		}
	}
	p.have = summarize(rules)
	p.missing = p.have.missing(p.found.Checks)

	var ids []int64
	for _, r := range rules {
		if r.SourceType == sourceRepo && r.RulesetID != 0 && !slices.Contains(ids, r.RulesetID) {
			ids = append(ids, r.RulesetID)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		rs, err := i.readRuleset(ctx, id)
		if err != nil {
			return p, err
		}
		if rs.str("enforcement") == "active" {
			p.target, p.name, p.url = id, rs.str("name"), rs.htmlURL(i.rulesURL(id))
			break
		}
	}
	if p.target == 0 && !p.missing.none() {
		p.name = rulesetName
	}

	if !p.afterMerge && p.noCI() {
		p.notes = append(p.notes, fmt.Sprintf("no CI job of %s that runs on every pull request was found, so the ruleset requires no status checks and Nibfin merges without waiting for CI; run gh nibfin init again after CI has run on a pull request, or add the checks at %s", i.p.Repo, p.url))
	}
	for _, w := range p.found.Skipped {
		hint := ""
		if w.Reason == templates.SkipNoRun {
			hint = "; run gh nibfin init again after it has run on one"
		}
		p.notes = append(p.notes, fmt.Sprintf("workflow %s (%s) is not a required check: %s%s", w.Name, w.Path, w.Reason, hint))
	}
	return p, nil
}

// applyRuleset writes what the plan found missing: one write for every
// changing rule item.
func (i *initRepo) applyRuleset(ctx context.Context) error {
	changes := op.Changes(i.ruleset.steps())
	if len(changes) == 0 {
		return nil
	}
	return op.TrackAll(ctx, changes, func() error { return i.writeRulesetItem(ctx) })
}

// writeRulesetItem reads the rules again and writes only what is still
// missing, into a fresh copy of the target ruleset or a new one.
func (i *initRepo) writeRulesetItem(ctx context.Context) error {
	p := &i.ruleset
	rules, _, err := i.allBranchRules(ctx)
	if err != nil {
		return err
	}
	m := summarize(rules).missing(p.found.Checks)
	if m.none() {
		return nil
	}
	if p.target == 0 {
		return i.createRuleset(ctx, m)
	}
	fresh, err := i.readRuleset(ctx, p.target)
	if err != nil {
		return err
	}
	body, current, err := writable(fresh)
	if err != nil {
		return op.Errorf(op.CodeRepoUnreadable, "complete the ruleset %s of %s: %v; init does not write it, since that could reset what is missing; change it at %s", p.name, i.p.Repo, err, p.url)
	}
	if body, err = withRules(body, complete(current, m)); err != nil {
		return err
	}
	if err := i.send(ctx, http.MethodPut, i.rulesetPath(p.target), body, nil); err != nil {
		return apiErr(fmt.Sprintf("complete the ruleset %s of %s (change it at %s)", p.name, i.p.Repo, p.url), err)
	}
	// The up-to-date read-back of the same ruleset compares against the
	// copy after this write, so these additions are not "changed beyond up
	// to date".
	written := ruleset(body)
	if got, err := i.readRuleset(ctx, p.target); err == nil {
		written = got
	}
	i.upToDate.wrote(p.target, written)
	return nil
}

func (i *initRepo) createRuleset(ctx context.Context, m missingRules) error {
	p := &i.ruleset
	body := map[string]any{
		"name":          rulesetName,
		"target":        "branch",
		"enforcement":   "active",
		"bypass_actors": []any{},
		"conditions":    map[string]any{"ref_name": map[string]any{"include": []string{"~DEFAULT_BRANCH"}, "exclude": []string{}}},
		"rules":         complete(nil, m),
	}
	var created ruleset
	err := i.send(ctx, http.MethodPost, i.repo.Base+"/rulesets", body, &created)
	if workflowpr.IsStatus(err, http.StatusUnprocessableEntity) {
		// Created meanwhile, for example by an earlier attempt: success when
		// the rules now hold.
		if rules, _, rerr := i.allBranchRules(ctx); rerr == nil && summarize(rules).missing(p.found.Checks).none() {
			return nil
		}
	}
	if err != nil {
		return apiErr(fmt.Sprintf("create the ruleset %s of %s (set it at %s)", rulesetName, i.p.Repo, i.rulesetsURL()), err)
	}
	var id int64
	_ = json.Unmarshal(created["id"], &id)
	p.url = created.htmlURL(p.url)
	if id != 0 {
		p.url = created.htmlURL(i.rulesURL(id))
	}
	return nil
}

// readBackRuleset confirms, rule item by rule item, that the rules on the
// default branch now provide everything init wants.
func (i *initRepo) readBackRuleset(ctx context.Context, checks *op.Checks, r op.Result, notApplied *[]string) error {
	p := i.ruleset
	steps := p.steps()
	if p.noPlan {
		r["ruleset"] = map[string]any{"available": false}
		checks.Set(steps[0], true, noPlanConfirm, "")
		return nil
	}
	rules, noPlan, err := i.allBranchRules(ctx)
	if err != nil {
		return err
	}
	have := summarize(rules)
	types := have.types
	if types == nil {
		types = []string{}
	}
	contexts := have.contexts
	if contexts == nil {
		contexts = []string{}
	}
	r["ruleset"] = map[string]any{"available": !noPlan, "name": p.name, "url": p.url, "rules": types, "requiredChecks": contexts}
	m := have.missing(p.found.Checks)
	for k, rule := range p.rules() {
		s := steps[k]
		switch {
		case rule.id == rulesetChecksItem && p.afterMerge:
			state := afterMergeAbsent
			if len(contexts) > 0 {
				state = afterMergeKept
			}
			checks.Set(s, true, state, "")
		case rule.id == rulesetChecksItem && p.noCI():
			checks.Set(s, true, noCIState+": no CI job found, set the required status check yourself at "+p.url, "")
		case rule.lacks(m):
			lack := rule.action
			if rule.id == rulesetChecksItem {
				lack = "require status check " + strings.Join(contextsOf(m.checks), ", ")
			}
			checks.Set(s, false, "absent", "the default branch lacks: "+lack)
		default:
			checks.Set(s, true, "present", "")
		}
	}
	if !m.none() {
		*notApplied = append(*notApplied, "the default branch lacks: "+strings.Join(m.list(), "; "))
	}
	return nil
}
