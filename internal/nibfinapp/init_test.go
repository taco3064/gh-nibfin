package nibfinapp

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// answering makes the Worker answer every request with status and body, and
// returns what was sent.
func answering(t *testing.T, status int, body string) *[]string {
	t.Helper()
	old := HTTPClient.Transport
	t.Cleanup(func() { HTTPClient.Transport = old })
	var sent []string
	HTTPClient.Transport = roundTripper(func(r *http.Request) (*http.Response, error) {
		var b []byte
		if r.Body != nil {
			b, _ = io.ReadAll(r.Body)
		}
		sent = append(sent, r.Method+" "+r.URL.RequestURI()+" "+string(b))
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return &sent
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestInitCalls(t *testing.T) {
	ctx := context.Background()
	sent := answering(t, 200, `{"state":"planned","hash":"h","steps":[{"id":"register"}]}`)
	if p, err := InitPlan(ctx, "ghu_t", 5, "o", "r", ""); err != nil || p.Hash != "h" || p.Steps[0].ID != "register" {
		t.Errorf("plan %+v %v", p, err)
	}
	if want := "POST /installations/5/repos/o/r/init/plan {}"; (*sent)[0] != want {
		t.Errorf("sent %q", *sent)
	}
	sent = answering(t, 200, `{"state":"applied","steps":[]}`)
	if _, err := InitApply(ctx, "ghu_t", 5, "o", "r", "h", "d"); err != nil || (*sent)[0] != `POST /installations/5/repos/o/r/init/apply {"discovery":"d","hash":"h"}` {
		t.Errorf("apply %v %q", err, *sent)
	}
	answering(t, 200, `{"state":"partial","steps":[]}`)
	if r, err := InitReadBack(ctx, "ghu_t", 5, "o", "r", ""); err != nil || r.State != InitPartial {
		t.Errorf("read-back %+v %v", r, err)
	}
	answering(t, 409, `{"code":"NOT_APPLIED","message":"m","visibility":"public","steps":[{"id":"pr","problem":"p"}]}`)
	if r, err := InitReadBack(ctx, "ghu_t", 5, "o", "r", ""); err != nil || r.State == InitConfirmed || r.Steps[0].Problem != "p" || string(r.Fields["visibility"]) != `"public"` {
		t.Errorf("different %+v %v", r, err)
	}
	answering(t, 409, `{"code":"PLAN_CHANGED","message":"m","plan":{}}`)
	_, err := InitApply(ctx, "ghu_t", 5, "o", "r", "h", "")
	if f := FailureOf(err); f == nil || f.WorkerCode() != "PLAN_CHANGED" || f.Details["plan"] == nil {
		t.Errorf("refusal %v", err)
	}
	for name, body := range map[string]string{
		"no state": `{}`, "no hash": `{"state":"planned","steps":[{"id":"a"}]}`, "no id": `{"state":"planned","hash":"h","steps":[{}]}`,
		"bad steps": `{"state":"confirmed","steps":3}`,
	} {
		answering(t, 200, body)
		_, planErr := InitPlan(ctx, "ghu_t", 5, "o", "r", "")
		_, readErr := InitReadBack(ctx, "ghu_t", 5, "o", "r", "")
		if op.Code(planErr) != op.CodeWorkerError && op.Code(readErr) != op.CodeWorkerError {
			t.Errorf("%s: %v, %v", name, planErr, readErr)
		}
	}
	answering(t, 200, `{}`)
	if _, err := InitApply(ctx, "ghu_t", 5, "o", "r", "h", ""); op.Code(err) != op.CodeWorkerError {
		t.Errorf("apply without a state: %v", err)
	}
}

func TestExclusionCalls(t *testing.T) {
	ctx := context.Background()
	const base = `"url":"u","you":{"login":"me","can_answer":true},"pending":true`
	sent := answering(t, 200, `{`+base+`,"state":"waiting-for-choice","record":{"id":1,"ref":"r"},"options":[{"number":1,"issue_change":"c"}],"bug_report":{"title":"t"}}`)
	e, err := ExclusionRead(ctx, "ghu_t", "o/r", 3)
	if err != nil || e.Options[0].IssueChange != "c" || e.BugReport.Title != "t" || !e.You.CanAnswer || (*sent)[0] != "GET /exclusion?repo=o%2Fr&issue=3 " {
		t.Errorf("read %+v %v %q", e, err, *sent)
	}
	for _, body := range []string{`{}`, `{` + base + `,"state":"else"}`, `{` + base + `,"state":"waiting-for-choice"}`} {
		answering(t, 200, body)
		if _, err := ExclusionRead(ctx, "ghu_t", "o/r", 3); op.Code(err) != op.CodeWorkerError {
			t.Errorf("%s: %v", body, err)
		}
	}
	sent = answering(t, 200, `{"read_back":{"decision":{"confirmed":true},"labels":{"confirmed":false,"remaining":["pause"]}}}`)
	a, err := ExclusionAnswer(ctx, "ghu_t", op.ExclusionReply{Repo: "o/r", Issue: 3, Ref: "r", Reply: "x"})
	if err != nil || !a.ReadBack.Decision.Confirmed || a.ReadBack.Labels.Remaining[0] != "pause" {
		t.Errorf("answer %+v %v", a, err)
	}
	if want := `POST /exclusion {"repo":"o/r","issue":3,"ref":"r","reply":"x"}`; (*sent)[0] != want {
		t.Errorf("sent %q", *sent)
	}
	// An answer is sent once.
	sent = answering(t, 502, `{"code":"GITHUB_UNAVAILABLE"}`)
	if _, err := ExclusionAnswer(ctx, "ghu_t", op.ExclusionReply{}); err == nil || len(*sent) != 1 {
		t.Errorf("sent %d times: %v", len(*sent), err)
	}
	answering(t, 200, `{}`)
	if _, err := ExclusionAnswer(ctx, "ghu_t", op.ExclusionReply{}); op.Code(err) != op.CodeWorkerError {
		t.Errorf("no read-back: %v", err)
	}
}
