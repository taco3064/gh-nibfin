package status

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/repair"
)

const jobA = "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11"

func pendingWith(run string) string {
	return repair.PendingMarker + "\nStopped.\n\n- Code: `STAGE_BLOCKED`\n- Run: " + run + "\n"
}

func recordFor(pending, status, action, extra string) string {
	return fmt.Sprintf("<!-- nibfin:repair -->\n<!-- nibfin:repair-state for=%s status=%s action=%s handled= -->\nlooked.\n\n- Category: E\n- Reason: why.\n%s- Done: Nothing.\n- Advice: Do it.\n",
		repair.Digest(pending), status, action, extra)
}

// pendingRoutes is an open Issue a:one#3 with the pending label and the
// given Core comments (by actor 7).
func pendingRoutes(state string, labels []string, bodies ...string) map[string]any {
	cs := []any{}
	for i, b := range bodies {
		cs = append(cs, map[string]any{"id": i + 1, "user": map[string]any{"id": 7}, "body": b,
			"html_url": fmt.Sprintf("https://github.com/a/one/issues/3#c%d", i+1), "created_at": fmt.Sprintf("2026-11-05T00:00:%02dZ", i+1)})
	}
	return map[string]any{
		"repos/a/one/issues/3": single("a/one", 3, state, nil, labels...),
		"repos/a/one/issues/3/events?per_page=100&page=1": []any{
			map[string]any{"event": "labeled", "created_at": "2026-11-05T00:00:00Z", "actor": map[string]any{"id": 7}, "label": map[string]any{"name": "pending"}},
		},
		"repos/a/one/issues/3/comments?per_page=100&page=1": cs,
	}
}

func jobOf(t *testing.T, routes map[string]any) (string, *op.Error) {
	t.Helper()
	setup(t, routes)
	return RepairJob(context.Background(), "github.com/a/one", 3)
}

func TestRepairJobAct(t *testing.T) {
	got, err := jobOf(t, pendingRoutes("open", []string{"scope", "pending"}, pendingWith("job "+strings.ToUpper(jobA))))
	if err != nil || got != jobA {
		t.Errorf("act = %q, %v", got, err)
	}
}

func TestRepairJobChooseFromRecord(t *testing.T) {
	p := pendingWith("unknown")
	opts := "\n### Options\n\n1. **A**\n   First.\n   Issue change: none.\n2. **B** (recommended)\n   Second.\n   Issue change: none.\n"
	rec := recordFor(p, "waiting-for-choice", "options", "- Run: job "+jobA+"\n") + opts
	setup(t, pendingRoutes("open", []string{"request", "pending"}, p, rec))
	is, err := readRepair(t)
	if err != nil || is.Repair == nil || is.Repair.State != repair.StateChoose || is.Repair.Job != jobA {
		t.Fatalf("withPending = %+v, %v", is.Repair, err)
	}
	got, err2 := RepairJob(context.Background(), "github.com/a/one", 3)
	if err2 != nil || got != jobA {
		t.Errorf("choose = %q, %v", got, err2)
	}
}

// readRepair runs withPending the way a repository read does.
func readRepair(t *testing.T) (Issue, error) {
	t.Helper()
	c, err := newREST("github.com")
	if err != nil {
		return Issue{}, err
	}
	r := &reader{c: c, host: "github.com"}
	var j issueStateJSON
	if err := r.get(context.Background(), "repos/a/one/issues/3", &j); err != nil {
		return Issue{}, err
	}
	return r.withPending(context.Background(), "a/one", toIssue(j.issueJSON)), nil
}

func TestWithPendingOldCommentNamesNoJob(t *testing.T) {
	setup(t, pendingRoutes("open", []string{"scope", "pending"}, pendingWith("https://github.com/o/r/actions/runs/1")))
	is, err := readRepair(t)
	if err != nil || is.Repair == nil || is.Repair.Job != "" {
		t.Errorf("repair = %+v, %v", is.Repair, err)
	}
}

func TestRepairJobNotFound(t *testing.T) {
	p := pendingWith("job " + jobA)
	pr := pendingRoutes("open", []string{"scope", "pending"}, p)
	pr["repos/a/one/issues/3"].(map[string]any)["pull_request"] = map[string]any{}
	moved := pendingRoutes("open", []string{"scope", "pending"}, p)
	moved["repos/a/one/issues/3"] = single("a/two", 3, "open", nil, "scope", "pending")
	for name, tc := range map[string]struct {
		routes map[string]any
		want   string
	}{
		"closed":      {pendingRoutes("closed", []string{"scope", "pending"}, p), "not open"},
		"pr":          {pr, "pull request"},
		"moved":       {moved, "not in that repository"},
		"no pending":  {pendingRoutes("open", []string{"scope"}, p), "no pending label"},
		"repairing":   {pendingRoutes("open", []string{"scope", "pending"}, p, strings.Replace(recordFor(p, "repairing", "wait", ""), " handled= -->", " handled= reset=2026-11-28T05:00:00Z -->", 1)), "not waiting on a person"},
		"no job":      {pendingRoutes("open", []string{"scope", "pending"}, pendingWith("unknown")), "names no run record"},
		"404":         {map[string]any{"repos/a/one/issues/3": &api.HTTPError{StatusCode: http.StatusNotFound, Message: "Not Found"}}, "does not exist"},
		"no comments": {pendingRoutes("open", []string{"scope", "pending"}), "names no run record"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := jobOf(t, tc.routes)
			if got != "" || err == nil || err.Code != op.CodeNotFound || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("RepairJob = %q, %v; want not_found with %q", got, err, tc.want)
			}
		})
	}
}

func TestRepairJobGitHubFailure(t *testing.T) {
	_, err := jobOf(t, map[string]any{"repos/a/one/issues/3": &api.HTTPError{StatusCode: http.StatusBadGateway, Message: "bad"}})
	if err == nil || err.Code != op.CodeGitHubAPIFailed {
		t.Errorf("err = %v", err)
	}
	if _, err := RepairJob(context.Background(), "a/one", 3); err == nil || err.Code != op.CodeInvalidRepo {
		t.Errorf("bad repo err = %v", err)
	}
}
