package setup

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// repoAPI is the codeAPI with the caller's registered repositories and a
// Worker that limits codes to the repositories asked for.
type repoAPI struct {
	*codeAPI
	registered []string
	incomplete bool
	// elsewhere leaves the installation out of the list.
	elsewhere bool
	// answer are the repositories of a created code; nil omits the field.
	answer []string
	bodies []string
}

func (a *repoAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/installations":
		list := []map[string]any{}
		if !a.elsewhere {
			list = append(list, map[string]any{"id": 5, "account": map[string]string{"login": "Octo", "type": "User"}, "repos": a.registered})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"installations": list, "complete": !a.incomplete})
	case r.Method == http.MethodPost && r.URL.Path == under+"/hosts/codes":
		body, _ := io.ReadAll(r.Body)
		a.bodies = append(a.bodies, string(body))
		out := map[string]any{"code": regCode, "expires_at": expires}
		if a.answer != nil {
			out["repos"] = a.answer
		}
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(out)
	default:
		a.codeAPI.ServeHTTP(w, r)
	}
}

func useRepoWorker(t *testing.T, registered ...string) *repoAPI {
	t.Helper()
	api := &repoAPI{codeAPI: useOwnedWorker(t), registered: registered}
	api.world.api = api
	return api
}

func TestHostCodeWithRepositories(t *testing.T) {
	ctx := context.Background()
	api := useRepoWorker(t, "octo/app", "octo/lib")
	user := strconv.FormatInt(userID, 10)
	for name, c := range map[string]struct{ given, answer []string }{
		"one":                       {[]string{"octo/app"}, []string{"octo/app"}},
		"several":                   {[]string{"octo/app", "octo/lib"}, []string{"octo/lib", "octo/app"}},
		"another case, given twice": {[]string{"Octo/App", "OCTO/APP"}, []string{"octo/app"}},
	} {
		api.answer, api.bodies = c.answer, nil
		p, r, err := op.Run(ctx, HostCode(HostCodeParams{Repos: c.given}), yes{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		code := "5." + user + "." + regCode
		if r["code"] != code || strings.Join(r["repos"].([]string), ",") != strings.Join(c.answer, ",") {
			t.Errorf("%s: %v", name, r)
		}
		if b, _ := json.Marshal(p); strings.Contains(string(b), regCode) || !strings.Contains(p.Steps[0].Detail, "limited to "+c.given[0]) {
			t.Errorf("%s: plan %s", name, b)
		}
		notes := strings.Join(r[op.ResultNotes].([]string), "\n")
		for _, want := range []string{"--code " + code, "no other station", "gh nibfin login claude"} {
			if !strings.Contains(notes, want) {
				t.Errorf("%s: notes lack %q: %s", name, want, notes)
			}
		}
		if len(api.bodies) != 1 || !strings.HasPrefix(api.bodies[0], `{"repos":[`) {
			t.Errorf("%s: bodies %q", name, api.bodies)
		}
	}

	// A code without repositories sends no body and reads as before.
	api.answer, api.bodies = nil, nil
	_, r, err := op.Run(ctx, HostCode(HostCodeParams{}), yes{})
	if err != nil || r["code"] != "5."+regCode || r["repos"] != nil || len(api.bodies) != 1 || api.bodies[0] != "" {
		t.Errorf("without repositories: %v %v %q", err, r, api.bodies)
	}
}

func TestHostCodeRefusesRepositories(t *testing.T) {
	ctx := context.Background()
	api := useRepoWorker(t, "octo/app")
	for _, bad := range []string{"", "octo", "octo/app/x", "octo/a b"} {
		if _, err := HostCode(HostCodeParams{Repos: []string{bad}}).Plan(ctx); op.Code(err) != op.CodeInvalidArgument {
			t.Errorf("%q: %v", bad, err)
		}
	}
	_, err := HostCode(HostCodeParams{Repos: []string{"octo/app", "octo/other"}}).Plan(ctx)
	if op.Code(err) != op.CodeInvalidArgument || !strings.Contains(err.Error(), "gh nibfin init -R octo/other") {
		t.Errorf("unregistered: %v", err)
	}
	api.elsewhere = true
	if _, err := HostCode(HostCodeParams{Repos: []string{"octo/app"}}).Plan(ctx); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("no registration here: %v", err)
	}
	// The Worker decides when its list is incomplete.
	api.incomplete = true
	if _, err := HostCode(HostCodeParams{Repos: []string{"octo/app"}}).Plan(ctx); err != nil {
		t.Errorf("incomplete list: %v", err)
	}
	if len(api.bodies) != 0 {
		t.Errorf("a refusal created a code: %q", api.bodies)
	}

	api.incomplete, api.elsewhere = false, false
	for name, answer := range map[string][]string{"no repos": nil, "another set": {"octo/lib"}, "more": {"octo/app", "octo/lib"}} {
		api.answer = answer
		_, r, err := op.Run(ctx, HostCode(HostCodeParams{Repos: []string{"octo/app"}}), yes{})
		if op.Code(err) != op.CodeWorkerError || r != nil || !strings.Contains(err.Error(), "did not confirm") || strings.Contains(err.Error(), regCode) {
			t.Errorf("%s: %v %v", name, err, r)
		}
	}
}

func TestHostListRepositories(t *testing.T) {
	ctx := context.Background()
	api := useOwnedWorker(t)
	limited := listedHost("rented", true)
	limited["repos"] = []string{"octo/app", "octo/lib"}
	api.hosts = []map[string]any{listedHost("box-1", false), limited}
	_, r, err := op.ReadBack(ctx, HostList(HostListParams{}))
	if err != nil {
		t.Fatal(err)
	}
	hosts := r["hosts"].([]RegisteredHost)
	if got := hosts[0].Line(); got != "Octo, gh, online, created 2026-12-08T10:00:00.000Z" {
		t.Errorf("line %q", got)
	}
	if got := hosts[1].Line(); got != "Octo, code, offline, created 2026-12-08T10:00:00.000Z, repositories octo/app, octo/lib" {
		t.Errorf("line %q", got)
	}
	if b, _ := json.Marshal(hosts[0]); strings.Contains(string(b), "repos") {
		t.Errorf("host %s", b)
	}
	limited["repos"] = []string{"a\x1b[31m/b"}
	if _, err := HostList(HostListParams{}).Plan(ctx); op.Code(err) != op.CodeWorkerError {
		t.Errorf("bad repository: %v", err)
	}
}
