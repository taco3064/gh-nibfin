package status

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/op"
)

const jobA = "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11"

// exclusion is the Worker's answer on a pending Issue in state.
func exclusion(state string) op.Exclusion {
	e := op.Exclusion{URL: "https://github.com/o/r/issues/1", Pending: true, State: state, Reason: "why."}
	e.You.Login = "me"
	e.You.CanAnswer = true
	return e
}

const (
	causeID  = 11
	recordID = 12
)

// jobSetup is an open Issue a/one#3 whose exclusion state is state, with a
// cause and a record comment of the given bodies, "" for none.
func jobSetup(t *testing.T, state string, labels []string, cause, rec string) (*fixture, *fakeWorker) {
	t.Helper()
	e := exclusion(state)
	routes := map[string]any{"repos/a/one/issues/3": single("a/one", 3, "open", nil, labels...)}
	if cause != "" {
		e.Cause = &op.ExclusionCause{URL: fmt.Sprintf("https://github.com/a/one/issues/3#issuecomment-%d", causeID)}
		routes[fmt.Sprintf("repos/a/one/issues/comments/%d", causeID)] = map[string]any{"body": cause}
	}
	if rec != "" {
		e.Record = &op.ExclusionRecord{ID: recordID, URL: "https://github.com/a/one/issues/3#issuecomment-12", Ref: "12:abc"}
		routes[fmt.Sprintf("repos/a/one/issues/comments/%d", recordID)] = map[string]any{"body": rec}
	}
	fx := setup(t, routes)
	w := &fakeWorker{url: hostWorkerURL, exclusions: map[string]op.Exclusion{"a/one#3": e}}
	fx.route.at = map[string]*fakeWorker{hostWorkerURL: w}
	return fx, w
}

func repairJob(t *testing.T) (string, *op.Error) {
	t.Helper()
	return RepairJob(context.Background(), "github.com/a/one", 3)
}

var pendingLabels = []string{"scope", "pending"}

func TestRepairJobFromCauseThenRecord(t *testing.T) {
	jobSetup(t, op.ExclusionNeedsPerson, pendingLabels, "- Run: job "+strings.ToUpper(jobA)+"\n", "- Run: job 1b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11\n")
	if got, err := repairJob(t); err != nil || got != jobA {
		t.Errorf("cause = %q, %v", got, err)
	}
	fx, _ := jobSetup(t, op.ExclusionWaitingForChoice, pendingLabels, "- Run: unknown\n", "- Run: job "+jobA+"\n")
	if got, err := repairJob(t); err != nil || got != jobA {
		t.Errorf("record = %q, %v", got, err)
	}
	if len(fx.gh.gets) != 4 {
		t.Errorf("reads = %v", fx.gh.gets)
	}
}

func TestRepairJobNotFound(t *testing.T) {
	run := "- Run: job " + jobA
	for name, tc := range map[string]struct {
		issue  map[string]any
		state  string
		labels []string
		cause  string
		want   string
	}{
		"closed":     {single("a/one", 3, "closed", nil, pendingLabels...), op.ExclusionNeedsPerson, pendingLabels, run, "not open"},
		"moved":      {single("a/two", 3, "open", nil, pendingLabels...), op.ExclusionNeedsPerson, pendingLabels, run, "not in that repository"},
		"no pending": {nil, op.ExclusionNeedsPerson, []string{"scope"}, run, "no pending label"},
		"repairing":  {nil, op.ExclusionRepairing, pendingLabels, run, "not waiting on a person"},
		"no job":     {nil, op.ExclusionNeedsPerson, pendingLabels, "- Run: unknown", "names no run record"},
		"no comment": {nil, op.ExclusionNeedsPerson, pendingLabels, "", "names no run record"},
	} {
		t.Run(name, func(t *testing.T) {
			fx, _ := jobSetup(t, tc.state, tc.labels, tc.cause, "")
			if tc.issue != nil {
				fx.gh.routes["repos/a/one/issues/3"] = tc.issue
			}
			got, err := repairJob(t)
			if got != "" || err == nil || err.Code != op.CodeNotFound || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("RepairJob = %q, %v; want not_found with %q", got, err, tc.want)
			}
		})
	}
	pr := single("a/one", 3, "open", nil, pendingLabels...)
	pr["pull_request"] = map[string]any{}
	for want, v := range map[string]any{"pull request": pr, "does not exist": &api.HTTPError{StatusCode: http.StatusNotFound, Message: "Not Found"}} {
		setup(t, map[string]any{"repos/a/one/issues/3": v})
		if _, err := repairJob(t); err == nil || err.Code != op.CodeNotFound || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v", want, err)
		}
	}
}

func TestRepairJobFailures(t *testing.T) {
	_, w := jobSetup(t, op.ExclusionNeedsPerson, pendingLabels, "x", "")
	w.exclusionErr = op.ErrAuthNeeded
	if _, err := repairJob(t); err == nil || err.Code != op.CodeAuthUnavailable {
		t.Errorf("no authorization = %v", err)
	}
	setup(t, map[string]any{"repos/a/one/issues/3": &api.HTTPError{StatusCode: http.StatusBadGateway, Message: "bad"}})
	if _, err := repairJob(t); err == nil || err.Code != op.CodeGitHubAPIFailed {
		t.Errorf("err = %v", err)
	}
	if _, err := RepairJob(context.Background(), "a/one", 3); err == nil || err.Code != op.CodeInvalidRepo {
		t.Errorf("bad repo err = %v", err)
	}
}
