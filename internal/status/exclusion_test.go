package status

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// pendingRead is withPending of the pending Issue o/r#1 on host, with the
// Worker answering e or err.
func pendingRead(t *testing.T, host string, e op.Exclusion, err error) (Issue, *fakeWorker) {
	t.Helper()
	fx := setup(t, map[string]any{events1: []any{}, "repos/o/r/issues/comments/6": map[string]any{"body": "- Run: job " + jobA}})
	w := &fakeWorker{url: hostWorkerURL, exclusions: map[string]op.Exclusion{"o/r#1": e}, exclusionErr: err}
	fx.route.at = map[string]*fakeWorker{hostWorkerURL: w}
	r := &reader{c: fx.gh, host: host}
	return r.withPending(context.Background(), "o/r", Issue{Number: 1, Pending: true}), w
}

func TestExclusionMapping(t *testing.T) {
	e := exclusion(op.ExclusionWaitingForChoice)
	e.Reason, e.Category, e.Done, e.Advice = "Two merges conflict.", "E", "Nothing.", "Choose."
	e.Cause = &op.ExclusionCause{URL: "https://github.com/o/r/issues/1#issuecomment-5"}
	e.Record = &op.ExclusionRecord{ID: 6, URL: "https://github.com/o/r/issues/1#issuecomment-6", Ref: "6:x"}
	e.Options = []op.ExclusionOption{{Number: 1, Title: "Keep", Consequence: "Stays.", IssueChange: "None."},
		{Number: 2, Title: "Drop", Consequence: "Goes.", IssueChange: "Gone.", Recommended: true}}
	is, _ := pendingRead(t, "github.com", e, nil)
	yes := true
	want := &Repair{State: "choose", Reason: "Two merges conflict.", Category: "E", Done: "Nothing.", Advice: "Choose.",
		Record: "https://github.com/o/r/issues/1#issuecomment-6", Job: jobA, CanAnswer: &yes,
		Options: []RepairOption{{Number: 1, Title: "Keep", Consequence: "Stays.", IssueChange: "None."},
			{Number: 2, Title: "Drop", Consequence: "Goes.", IssueChange: "Gone.", Recommended: true}}}
	if !reflect.DeepEqual(is.Repair, want) || is.PendingComment != "https://github.com/o/r/issues/1#issuecomment-5" || is.PendingCommentError != nil {
		t.Errorf("choose = %+v", is.Repair)
	}

	// A Scope stop links its scope-request comment, which is the cause.
	e = exclusion(op.ExclusionNeedsPerson)
	e.You.CanAnswer = false
	e.Cause = &op.ExclusionCause{URL: "https://github.com/o/r/issues/1#issuecomment-3"}
	e.Steps = []op.ExclusionStep{{Text: "Upgrade.", Command: "gh nibfin upgrade", Link: "https://example.com"}}
	e.BugReport = &op.ExclusionBugReport{URL: "u", Title: "t", Body: "b"}
	is, _ = pendingRead(t, "github.com", e, nil)
	if r := is.Repair; r == nil || r.State != "act" || *r.CanAnswer || is.PendingComment != e.Cause.URL ||
		!reflect.DeepEqual(r.Steps, []RepairStep{{Text: "Upgrade.", Command: "gh nibfin upgrade", Link: "https://example.com"}}) ||
		!reflect.DeepEqual(r.BugReport, &RepairBugReport{URL: "u", Title: "t", Body: "b"}) {
		t.Errorf("act = %+v", is.Repair)
	}

	is, _ = pendingRead(t, "github.com", exclusion(op.ExclusionRepairing), nil)
	if is.Repair == nil || is.Repair.State != "repairing" || is.PendingComment != "" || is.Repair.Job != "" {
		t.Errorf("repairing = %+v", is.Repair)
	}

	// pending was removed since the Issue was listed.
	if is, _ = pendingRead(t, "github.com", op.Exclusion{}, nil); is.Repair != nil || is.PendingCommentError != nil {
		t.Errorf("not pending = %+v", is)
	}
}

func TestExclusionUnread(t *testing.T) {
	is, _ := pendingRead(t, "github.com", op.Exclusion{}, op.ErrAuthNeeded)
	if is.Repair != nil || is.PendingCommentError == nil || is.PendingCommentError.Code != op.CodeAuthUnavailable {
		t.Errorf("no authorization = %+v", is)
	}
	is, _ = pendingRead(t, "github.com", op.Exclusion{}, op.Errorf(op.CodeWorkerError, "ISSUE_HISTORY_TOO_LONG: too long"))
	if is.Repair != nil || is.PendingCommentError == nil || !strings.Contains(is.PendingCommentError.Error(), "too long") {
		t.Errorf("failure = %+v", is)
	}
	is, w := pendingRead(t, "ghe.example", op.Exclusion{}, nil)
	if is.Repair != nil || is.PendingCommentError == nil || len(w.exclusionReads) != 0 {
		t.Errorf("another host = %+v, reads %v", is, w.exclusionReads)
	}
}

// The exclusion state is read with the App user token, which Exclusion takes,
// with or without a station here; the host key only reads the status.
func TestExclusionReadWithAndWithoutStation(t *testing.T) {
	for name, state := range map[string]string{"station": op.HostPresent, "no station": op.HostAbsent} {
		w := hostWorker()
		w.exclusions = map[string]op.Exclusion{"o/r#7": exclusion(op.ExclusionNeedsPerson)}
		setup(t, contractRoutes())
		useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, at: map[string]*fakeWorker{hostWorkerURL: w},
			probe: &fakeProbe{state: state, report: presentHost(), keys: ownKey("hk")}})
		is := run(t, "github.com/o/r")["issues"].([]Issue)
		if len(is) != 1 || is[0].Repair == nil || !reflect.DeepEqual(w.exclusionReads, []string{"o/r#7"}) {
			t.Errorf("%s: %+v, reads %v", name, is, w.exclusionReads)
		}
		for _, k := range w.keys {
			if state != op.HostPresent || k != "hk" {
				t.Errorf("%s: host key reads %q", name, w.keys)
			}
		}
	}
}
