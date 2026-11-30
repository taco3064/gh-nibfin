package templates

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// RequiredCheck is one status check a ruleset can require: a CI job's name as
// GitHub reports it (a matrix job with its values expanded) and the id of the
// app that reports it, 0 when GitHub did not say.
type RequiredCheck struct {
	Context       string `json:"context"`
	IntegrationID int64  `json:"integrationId,omitempty"`
}

// Skipped reasons: why a workflow that runs on pull requests gives no
// required check.
const (
	// SkipFiltered is a workflow GitHub can skip on a pull request; a
	// required check of it would stay Pending and block the merge.
	SkipFiltered = "it does not run on every pull request"
	// SkipNoRun is a workflow that has not run on a pull request yet, so its
	// job names are unknown.
	SkipNoRun = "no run on a pull request yet"
)

// SkippedWorkflow is a pull_request workflow that gives no required check.
type SkippedWorkflow struct {
	Name, Path, Reason string
}

// CheckNames are the status checks a repository's CI reports on every pull
// request, and the pull_request workflows that gave none.
type CheckNames struct {
	Checks  []RequiredCheck
	Skipped []SkippedWorkflow
}

// RequiredChecks finds the status checks repo's CI reports on every pull
// request into defaultBranch. A workflow counts when it is active, is not one
// of Nibfin's own nibfin-* files, and its default-branch file runs on
// pull_request without a filter that lets GitHub skip it (paths,
// paths-ignore, branches-ignore, branches without defaultBranch, or types
// without synchronize). The check names are the job names of its latest
// pull_request run, which GitHub reports with matrices expanded; the workflow
// files alone would need their expressions evaluated. A workflow with no
// pull_request run yet gives none. Each check keeps the app id of its check
// run. repo is HOST/OWNER/REPO; client must be a client for HOST.
func RequiredChecks(ctx context.Context, client RESTClient, repo, defaultBranch string) (CheckNames, error) {
	var out CheckNames
	base, err := repoBase(repo)
	if err != nil {
		return out, err
	}
	workflows, err := listWorkflows(ctx, client, base, repo)
	if err != nil {
		return out, err
	}
	fail := func(what string, err error) error {
		return op.Wrap(op.CodeWorkflowsUnreadable, fmt.Errorf("%s of %s: %w", what, repo, err))
	}
	for _, w := range workflows {
		raw, found, err := readFile(ctx, client, base, w.Path, "")
		if err != nil {
			return out, fail("read "+w.Path, err)
		}
		if !found {
			continue
		}
		on, every, err := pullRequestTrigger(raw, defaultBranch)
		if err != nil {
			return out, fail("read "+w.Path, err)
		}
		if !on {
			continue
		}
		if !every {
			out.Skipped = append(out.Skipped, SkippedWorkflow{w.Name, w.Path, SkipFiltered})
			continue
		}
		checks, err := runChecks(ctx, client, base, w.ID)
		if err != nil {
			return out, fail("read the pull request jobs of "+w.Path, err)
		}
		if len(checks) == 0 {
			out.Skipped = append(out.Skipped, SkippedWorkflow{w.Name, w.Path, SkipNoRun})
			continue
		}
		for _, c := range checks {
			if !slices.ContainsFunc(out.Checks, func(x RequiredCheck) bool { return x.Context == c.Context }) {
				out.Checks = append(out.Checks, c)
			}
		}
	}
	return out, nil
}

// runChecks reads the jobs of the workflow's latest pull_request run; none
// when it has not run on a pull request.
func runChecks(ctx context.Context, client RESTClient, base string, workflowID int64) ([]RequiredCheck, error) {
	var runs struct {
		Runs []struct {
			ID int64 `json:"id"`
		} `json:"workflow_runs"`
	}
	p := fmt.Sprintf("%s/actions/workflows/%d/runs?event=pull_request&per_page=1", base, workflowID)
	if err := client.DoWithContext(ctx, http.MethodGet, p, nil, &runs); err != nil {
		return nil, err
	}
	if len(runs.Runs) == 0 {
		return nil, nil
	}
	run := runs.Runs[0].ID
	var out []RequiredCheck
	var app int64
	seen := 0
	for page := 1; ; page++ {
		var jobs struct {
			TotalCount int `json:"total_count"`
			Jobs       []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"jobs"`
		}
		p := fmt.Sprintf("%s/actions/runs/%d/jobs?filter=latest&per_page=%d&page=%d", base, run, perPage, page)
		if err := client.DoWithContext(ctx, http.MethodGet, p, nil, &jobs); err != nil {
			return nil, err
		}
		for _, j := range jobs.Jobs {
			if j.Name == "" {
				continue
			}
			// The jobs of one run report through the same app; its id is
			// read once, from the first job's check run.
			if len(out) == 0 {
				var cr struct {
					App struct {
						ID int64 `json:"id"`
					} `json:"app"`
				}
				if err := client.DoWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/check-runs/%d", base, j.ID), nil, &cr); err != nil {
					return nil, err
				}
				app = cr.App.ID
			}
			out = append(out, RequiredCheck{Context: j.Name, IntegrationID: app})
		}
		seen += len(jobs.Jobs)
		if len(jobs.Jobs) < perPage || seen >= jobs.TotalCount {
			return out, nil
		}
	}
}

// pullRequestTrigger reports whether the workflow's on: has pull_request and
// whether that trigger runs on every pull request into defaultBranch.
func pullRequestTrigger(raw []byte, defaultBranch string) (on, every bool, err error) {
	events, err := triggers(raw)
	if err != nil || !slices.Contains(events, "pull_request") {
		return false, false, err
	}
	var doc struct {
		On yaml.Node `yaml:"on"`
	}
	_ = yaml.Unmarshal(raw, &doc)
	if doc.On.Kind != yaml.MappingNode {
		return true, true, nil
	}
	var pr *yaml.Node
	for i := 0; i+1 < len(doc.On.Content); i += 2 {
		if doc.On.Content[i].Value == "pull_request" {
			pr = doc.On.Content[i+1]
		}
	}
	if pr == nil || pr.Kind != yaml.MappingNode {
		// pull_request: with no settings (null or empty).
		return true, true, nil
	}
	for i := 0; i+1 < len(pr.Content); i += 2 {
		v := pr.Content[i+1]
		switch pr.Content[i].Value {
		case "paths", "paths-ignore", "branches-ignore":
			return true, false, nil
		case "branches":
			if !slices.Contains(scalars(v), defaultBranch) {
				return true, false, nil
			}
		case "types":
			if !slices.Contains(scalars(v), "synchronize") {
				return true, false, nil
			}
		}
	}
	return true, true, nil
}

// scalars are the strings of a string or a list of strings.
func scalars(n *yaml.Node) []string {
	switch n.Kind {
	case yaml.ScalarNode:
		return []string{n.Value}
	case yaml.SequenceNode:
		var out []string
		for _, item := range n.Content {
			if item.Kind == yaml.ScalarNode {
				out = append(out, item.Value)
			}
		}
		return out
	}
	return nil
}
