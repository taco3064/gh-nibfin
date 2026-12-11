package setup

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// hostAPI is the Worker's endpoints a station uses, recording each request
// with its Authorization.
type hostAPI struct {
	calls []string
}

func (a *hostAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	a.calls = append(a.calls, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
	reply := func(status int, v any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /installations":
		reply(200, map[string]any{"installations": []any{map[string]any{"id": 5, "account": map[string]string{"login": "acme", "type": "Organization"}, "repos": []string{"acme/app"}, "hosts": []any{}}, map[string]any{"id": 6, "account": map[string]string{"login": "Octo", "type": "User"}, "repos": []string{}, "hosts": []any{}}}, "complete": true})
	case "POST /installations/5/hosts":
		key := "hk-gh"
		if strings.Contains(string(body), "code") {
			key = "hk-code"
		}
		reply(201, map[string]string{"host": "box", "key": key})
	case "GET /exclusion":
		reply(200, map[string]any{"url": "https://github.com/acme/app/issues/3", "pending": true, "state": "needs-person", "you": map[string]any{"login": "Octo"}})
	case "POST /exclusion":
		reply(200, map[string]any{"written": true, "read_back": map[string]any{"decision": map[string]any{"confirmed": true}, "labels": map[string]any{"confirmed": true}}})
	case "GET /installations/5/status":
		reply(403, map[string]string{"code": "HOST_NOT_ALLOWED"})
	case "DELETE /installations/5/hosts/self":
		reply(200, map[string]string{"state": "revoked"})
	default:
		reply(404, map[string]string{"code": "NOT_FOUND"})
	}
}

func TestHostSide(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	api := &hostAPI{}
	w.api = api
	c, err := HostSide{}.Caller(ctx)
	if err != nil || c != (op.Caller{Login: "Octo", ID: userID}) {
		t.Errorf("Caller = %+v, %v", c, err)
	}
	old := latestImage
	t.Cleanup(func() { latestImage = old })
	latestImage = func(context.Context) (string, error) { return "image@sha256:a", nil }
	if ref, _ := (HostSide{}).Image(ctx); ref != "image@sha256:a" {
		t.Error(ref)
	}
	if u := (HostSide{}).WorkerURL(); !strings.HasPrefix(u, "https://") {
		t.Error(u)
	}

	// Without a token and nobody to ask, nothing is sent to the Worker.
	if _, err := (HostSide{}).Installations(ctx, op.AuthIO{}); err != op.ErrAuthNeeded || len(api.calls) != 0 || w.authorizations != 0 {
		t.Fatalf("no token: %v, %v", err, api.calls)
	}
	io := op.AuthIO{Interact: w.ia}
	list, err := HostSide{}.Installations(ctx, io)
	if err != nil || len(list) != 2 || list[0].ID != 5 || list[0].Login != "acme" || list[0].Type != "Organization" || len(list[0].Repos) != 1 {
		t.Errorf("installations %+v %v", list, err)
	}
	if key, err := (HostSide{}).RegisterHost(ctx, io, 5, "box"); key != "hk-gh" || err != nil {
		t.Errorf("register %q %v", key, err)
	}
	if key, err := (HostSide{}).RegisterHostWithCode(ctx, 5, "box", "nibfinreg_x"); key != "hk-code" || err != nil {
		t.Errorf("register with code %q %v", key, err)
	}
	if ok, err := (HostSide{}).KeyValid(ctx, 5, "hk-code"); !ok || err != nil {
		t.Errorf("a code host's key: %v %v", ok, err)
	}
	if err := (HostSide{}).RevokeSelf(ctx, 5, "hk-code"); err != nil {
		t.Error(err)
	}
	// Host endpoints get the host key, a registration code none, and the rest
	// the App user token; the gh token goes nowhere (world.serve).
	want := []string{"GET /installations Bearer ghu_1", "POST /installations/5/hosts Bearer ghu_1", "POST /installations/5/hosts ", "GET /installations/5/status Bearer hk-code", "DELETE /installations/5/hosts/self Bearer hk-code"}
	if strings.Join(api.calls, ";") != strings.Join(want, ";") {
		t.Errorf("calls %q", api.calls)
	}

	// The exclusion routes take the App user token, never a host key, and
	// nothing without one.
	api.calls = nil
	if e, err := (HostSide{}).ReadExclusion(ctx, op.AuthIO{}, "acme/app", 3); err != nil || e.State != op.ExclusionNeedsPerson {
		t.Errorf("exclusion %+v %v", e, err)
	}
	if a, err := (HostSide{}).AnswerExclusion(ctx, op.AuthIO{}, op.ExclusionReply{Repo: "acme/app", Issue: 3, Ref: "r", Option: 1}); err != nil || !a.ReadBack.Labels.Confirmed {
		t.Errorf("answer %+v %v", a, err)
	}
	if got := strings.Join(api.calls, ";"); got != "GET /exclusion Bearer ghu_1;POST /exclusion Bearer ghu_1" {
		t.Errorf("calls %q", got)
	}

	newGitHub = func() (RESTClient, error) { return nil, op.Errorf(op.CodeAuthUnavailable, "no") }
	if _, err := (HostSide{}).Caller(ctx); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("no login: %v", err)
	}
	if _, err := (HostSide{}).Installations(ctx, io); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("no login: %v", err)
	}
}
