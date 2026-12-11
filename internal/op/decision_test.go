package op

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

const issueURL = "https://github.com/o/r/issues/1"

// refusal is a refusal of the Worker with its code.
type refusal string

func (r refusal) Error() string      { return string(r) + ": refused" }
func (r refusal) WorkerCode() string { return string(r) }

// fakeExclusions is the Worker's exclusion routes for one Issue.
type fakeExclusions struct {
	view Exclusion
	// needAuth refuses a call that reaches nobody, until one does.
	needAuth  bool
	readErr   error
	answerErr error
	answered  ExclusionAnswered
	reads     int
	answers   []ExclusionReply
}

func (f *fakeExclusions) reach(io AuthIO) error {
	if f.needAuth && io.Interact == nil && io.Terminal == nil {
		return ErrAuthNeeded
	}
	f.needAuth = false
	return nil
}

func (f *fakeExclusions) ReadExclusion(_ context.Context, io AuthIO, repo string, issue int) (Exclusion, error) {
	if err := f.reach(io); err != nil {
		return Exclusion{}, err
	}
	if repo != "o/r" || issue != 1 {
		return Exclusion{}, refusal("ISSUE_NOT_FOUND")
	}
	f.reads++
	return f.view, f.readErr
}

func (f *fakeExclusions) AnswerExclusion(_ context.Context, io AuthIO, r ExclusionReply) (ExclusionAnswered, error) {
	if err := f.reach(io); err != nil {
		return ExclusionAnswered{}, err
	}
	f.answers = append(f.answers, r)
	return f.answered, f.answerErr
}

func decisionBy(author string, option int) *ExclusionDecision {
	d := &ExclusionDecision{Author: author}
	if option != 0 {
		d.Option = &option
	}
	return d
}

// readBackOf is an answer whose newest decision is n.
func readBackOf(n *ExclusionDecision, confirmed bool, remaining ...string) ExclusionAnswered {
	rb := &ExclusionReadBack{}
	rb.Decision.Confirmed, rb.Decision.Newest = confirmed, n
	rb.Labels.Confirmed, rb.Labels.Remaining = len(remaining) == 0, remaining
	return ExclusionAnswered{ReadBack: rb}
}

// decisionSetup is a pending, paused Issue waiting for a choice.
func decisionSetup(t *testing.T) *fakeExclusions {
	t.Helper()
	view := Exclusion{URL: issueURL, Pending: true, Paused: true, State: ExclusionWaitingForChoice, Reason: "Two merges conflict.",
		Options: []ExclusionOption{{Number: 1, Title: "Keep it"}, {Number: 2, Title: "Drop it", Recommended: true}},
		Record:  &ExclusionRecord{ID: 6, Ref: "6:abc"}}
	view.You.Login, view.You.CanAnswer = "me", true
	f := &fakeExclusions{view: view, answered: readBackOf(decisionBy("me", 2), true)}
	old, oldHosts := Exclusions, knownHosts
	Exclusions = f
	knownHosts = func() []string { return []string{"github.com", "ghe.example.com"} }
	t.Cleanup(func() { Exclusions, knownHosts = old, oldHosts })
	return f
}

func resume(p ResumeParams, issues ...string) Operation {
	if issues == nil {
		issues = []string{"1"}
	}
	p.IssuesParams = IssuesParams{Repo: "github.com/o/r", Issues: issues}
	return Resume(p)
}

func runResume(t *testing.T, o Operation) (Plan, Result, []string, error) {
	t.Helper()
	var phases []string
	ctx := WithProgress(context.Background(), func(e Event) { phases = append(phases, e.ID+" "+e.Phase) })
	p, res, err := Run(ctx, o, noConfirm())
	return p, res, phases, err
}

func checksOf(res Result) []Check {
	c, _ := res[ResultItems].([]Check)
	return c
}

func TestResumeOption(t *testing.T) {
	f := decisionSetup(t)
	p, res, phases, err := runResume(t, resume(ResumeParams{Option: 2}))
	if err != nil {
		t.Fatal(err)
	}
	want := []Step{
		{ID: "decision:" + issueURL, Action: "add comment", Target: issueURL, Detail: `decision for option 2, "Drop it" (recommended)`, Current: "no decision", Next: "option 2 by me"},
		{ID: "issue:" + issueURL, Action: "remove label", Target: issueURL, Detail: "pause, pending", Current: "pause, pending", Next: "no pause or pending"},
	}
	if p.Confirm || p.Repo != "github.com/o/r" || !reflect.DeepEqual(p.Steps, want) {
		t.Fatalf("plan = %+v", p)
	}
	if !reflect.DeepEqual(f.answers, []ExclusionReply{{Repo: "o/r", Issue: 1, Ref: "6:abc", Option: 2}}) {
		t.Errorf("answers = %+v", f.answers)
	}
	items := checksOf(res)
	if len(items) != 2 || !items[0].Confirmed || items[0].State != "option 2 by me" || !items[1].Confirmed || items[1].State != "no pause or pending" || res[issueURL] != "resumed" {
		t.Errorf("result = %+v", res)
	}
	wantPhases := []string{"decision:" + issueURL + " started", "issue:" + issueURL + " started", "decision:" + issueURL + " done", "issue:" + issueURL + " done"}
	if !reflect.DeepEqual(phases, wantPhases) {
		t.Errorf("progress = %v", phases)
	}
}

func TestResumeReply(t *testing.T) {
	f := decisionSetup(t)
	f.answered = readBackOf(decisionBy("me", 0), true)
	reply := "\n  Keep the sentence,\r\nbut \x1b[31mmove it.\n\n"
	p, res, _, err := runResume(t, resume(ResumeParams{Reply: reply}))
	if err != nil {
		t.Fatal(err)
	}
	if st := p.Steps[0]; st.Detail != "Keep the sentence,\nbut [31mmove it." || st.Next != "a reply by me" || st.NoChange {
		t.Errorf("step = %+v", st)
	}
	if f.answers[0].Reply != "Keep the sentence,\r\nbut \x1b[31mmove it." || f.answers[0].Option != 0 {
		t.Errorf("answers = %+v", f.answers)
	}
	if c := checksOf(res)[0]; !c.Confirmed || c.State != "a reply by me" {
		t.Errorf("item = %+v", c)
	}
}

func TestResumeReplyNumberAndNoChange(t *testing.T) {
	f := decisionSetup(t)
	p, _, _, err := runResume(t, resume(ResumeParams{Reply: " 2 "}))
	if err != nil || p.Steps[0].Next != "option 2 by me" || p.Steps[0].NoChange {
		t.Fatalf("plan = %+v, %v", p.Steps, err)
	}
	for name, rp := range map[string]ResumeParams{"option": {Option: 2}, "number": {Reply: "2"}, "marked": {Reply: "<!-- nibfin:decision option=2 -->\nyes"}} {
		f.view.Newest = decisionBy("me", 2)
		p, _, phases, err := runResume(t, resume(rp))
		if err != nil || !p.Steps[0].NoChange || !strings.HasPrefix(p.Steps[0].Detail, "already your newest decision: ") || p.Steps[0].Current != "option 2 by me" {
			t.Errorf("%s: plan = %+v, %v", name, p.Steps, err)
		}
		// The comment is not written again, so it has no progress.
		if len(phases) != 2 {
			t.Errorf("%s: progress = %v", name, phases)
		}
	}
	// Someone else's, another option, or one's own words is a change.
	for name, n := range map[string]*ExclusionDecision{"bob": decisionBy("bob", 2), "other": decisionBy("me", 1), "words": decisionBy("me", 0)} {
		f.view.Newest = n
		p, err := resume(ResumeParams{Option: 2}).Plan(context.Background())
		if err != nil || p.Steps[0].NoChange {
			t.Errorf("%s: plan = %+v, %v", name, p.Steps, err)
		}
	}
}

func TestResumeDecisionRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		params ResumeParams
		issues []string
		change func(*fakeExclusions)
		code   string
		want   string
	}{
		"both flags":   {params: ResumeParams{Option: 1, Reply: "x"}, code: CodeInvalidArgument, want: "cannot be used together"},
		"blank reply":  {params: ResumeParams{Reply: " \n\ufeff "}, code: CodeInvalidArgument, want: "--reply is empty"},
		"negative":     {params: ResumeParams{Option: -1}, code: CodeInvalidArgument, want: "1 or more"},
		"two issues":   {params: ResumeParams{Reply: "x"}, issues: []string{"1", "2"}, code: CodeInvalidArgument, want: "--reply answers one Issue; 2 were given"},
		"another host": {params: ResumeParams{Option: 1}, issues: []string{"https://ghe.example.com/o/r/issues/1"}, code: CodeInvalidArgument, want: "only with repositories on github.com"},
		"unlisted":     {params: ResumeParams{Option: 3}, code: CodeInvalidArgument, want: "the options are 1, 2 (recommended: 2)"},
		"no pending": {params: ResumeParams{Option: 1}, change: func(f *fakeExclusions) { f.view.Pending = false }, code: CodeInvalidArgument,
			want: "has no pending label, so there is no repair record to answer; use resume without --option"},
		"act": {params: ResumeParams{Option: 1}, change: func(f *fakeExclusions) {
			f.view.State, f.view.Reason = ExclusionNeedsPerson, "Two \x1b[31mmerges."
		}, code: CodeInvalidArgument, want: "in the act repair state (Two [31mmerges.), not choose"},
		"repairing": {params: ResumeParams{Option: 1}, change: func(f *fakeExclusions) { f.view.State = ExclusionRepairing }, code: CodeInvalidArgument, want: "repairing repair state"},
		"no write": {params: ResumeParams{Reply: "x"}, change: func(f *fakeExclusions) { f.view.You.CanAnswer = false }, code: CodeInvalidArgument,
			want: "answering needs write permission on o/r"},
		"not found": {params: ResumeParams{Option: 1}, issues: []string{"2"}, code: CodeNotFound, want: "not found"},
		"history": {params: ResumeParams{Option: 1}, change: func(f *fakeExclusions) { f.readErr = refusal("ISSUE_HISTORY_TOO_LONG") }, code: CodeWorkerError,
			want: "; see " + issueURL},
	} {
		t.Run(name, func(t *testing.T) {
			f := decisionSetup(t)
			if tc.change != nil {
				tc.change(f)
			}
			_, _, _, err := runResume(t, resume(tc.params, tc.issues...))
			if Code(err) != tc.code || !strings.Contains(err.Error(), tc.want) || len(f.answers) != 0 {
				t.Errorf("err = %v, answers %v", err, f.answers)
			}
		})
	}
}

func TestResumeAnswerRefused(t *testing.T) {
	for worker, code := range map[string]string{
		"RECORD_CHANGED": CodeNotApplied, "NOT_PENDING": CodeInvalidArgument, "NOT_WAITING_FOR_CHOICE": CodeInvalidArgument,
		"OPTION_UNKNOWN": CodeInvalidArgument, "REPLY_INVALID": CodeInvalidArgument, "WRITE_PERMISSION_REQUIRED": CodeInvalidArgument,
		"ISSUE_HISTORY_TOO_LONG": CodeWorkerError,
	} {
		f := decisionSetup(t)
		f.answerErr = Wrap(CodeWorkerError, refusal(worker))
		_, res, phases, err := runResume(t, resume(ResumeParams{Option: 2}))
		if code == CodeWorkerError {
			if Code(err) != code {
				t.Errorf("%s: %v", worker, err)
			}
			continue
		}
		if Code(err) != code || res != nil || len(phases) != 4 || !strings.HasSuffix(phases[3], PhaseFailed) {
			t.Errorf("%s: %v, %v, %v", worker, err, res, phases)
		}
		if worker == "RECORD_CHANGED" && !strings.Contains(err.Error(), "changed; run gh nibfin status again") {
			t.Errorf("message = %v", err)
		}
	}
}

func TestResumeReadBackDiffers(t *testing.T) {
	f := decisionSetup(t)
	f.answered = readBackOf(decisionBy("bob", 0), false)
	_, res, _, err := runResume(t, resume(ResumeParams{Option: 2}))
	if Code(err) != CodeNotApplied || !strings.Contains(err.Error(), "a reply by bob") {
		t.Fatalf("err = %v", err)
	}
	if c := checksOf(res); c[0].Confirmed || c[0].Reason != "the newest decision is a reply by bob" || !c[1].Confirmed {
		t.Errorf("items = %+v", c)
	}
	f.answered = readBackOf(decisionBy("me", 2), true, "pause")
	_, res, _, err = runResume(t, resume(ResumeParams{Option: 2}))
	if Code(err) != CodeNotApplied || res[issueURL] != nil || checksOf(res)[1].Reason != "has [pause]" {
		t.Errorf("labels = %v, %+v", err, res)
	}
}

// An answer sent without one coming back: the labels are read, and the
// decision is not claimed.
func TestResumeLostAnswer(t *testing.T) {
	f := decisionSetup(t)
	f.answerErr = Errorf(CodeWorkerError, "no answer")
	o := resume(ResumeParams{Option: 2})
	p, err := o.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f.view.Pending, f.view.Paused = false, false
	res, err := Finish(context.Background(), o, p, false)
	if Code(err) != CodeWorkerError {
		t.Fatalf("err = %v", err)
	}
	if c := checksOf(res); len(c) != 2 || c[0].Confirmed || c[0].Reason != "could not be read back" || !c[1].Confirmed {
		t.Errorf("items = %+v", c)
	}
	if len(f.answers) != 1 {
		t.Errorf("sent %d times", len(f.answers))
	}
}

// Without a usable token the plan reaches nobody; Apply authorizes, reads and
// refuses before it writes.
func TestResumeAuthorizes(t *testing.T) {
	f := decisionSetup(t)
	f.needAuth = true
	p, res, phases, err := runResume(t, resume(ResumeParams{Option: 2, Interact: &recInteract{}}))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Steps) != 3 || p.Steps[0].ID != "login:nibfin" || !p.Steps[1].AfterStart || !p.Steps[2].AfterStart {
		t.Fatalf("plan = %+v", p.Steps)
	}
	if c := checksOf(res); len(c) != 3 || !c[0].Confirmed || !c[1].Confirmed || !c[2].Confirmed || len(f.answers) != 1 {
		t.Errorf("items = %+v", c)
	}
	if phases[0] != "login:nibfin started" || phases[1] != "login:nibfin done" {
		t.Errorf("progress = %v", phases)
	}

	f = decisionSetup(t)
	f.needAuth, f.view.You.CanAnswer = true, false
	_, _, phases, err = runResume(t, resume(ResumeParams{Option: 2, Interact: &recInteract{}}))
	if Code(err) != CodeInvalidArgument || len(f.answers) != 0 || phases[1] != "login:nibfin done" {
		t.Errorf("refusal after authorizing = %v, %v", err, phases)
	}

	f = decisionSetup(t)
	f.needAuth = true
	_, _, phases, err = runResume(t, resume(ResumeParams{Option: 2}))
	if Code(err) != CodeAuthUnavailable || len(f.answers) != 0 || phases[1] != "login:nibfin failed" {
		t.Errorf("nobody to reach = %v, %v", err, phases)
	}
}
