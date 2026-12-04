package status

import (
	"context"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// With a test profile status always takes the Worker route: the Actions
// runners and workflow files belong to no profile.
func TestProfileNeverTakesTheEarlierRoute(t *testing.T) {
	absent := func() *fakeProbe { return &fakeProbe{state: op.HostAbsent} }
	for _, tc := range []struct {
		name string
		f    routeFixture
		code string
		says []string
	}{
		{"nothing set up", routeFixture{probe: absent()}, op.CodeWorkerMissing, []string{"profile e2e", "gh nibfin setup", "gh nibfin runner add"}},
		{"setup without records", routeFixture{caller: op.Caller{SetupAccount: true}, probe: absent()}, op.CodeWorkerMissing, []string{"run gh nibfin setup"}},
		{"no gist scope", routeFixture{probe: absent(), gistErr: op.Errorf(op.CodeScopeMissing, "no gist")}, op.CodeScopeMissing, []string{"no gist"}},
		{"gist failure", routeFixture{probe: absent(), gistErr: op.Errorf(op.CodeGitHubAPIFailed, "boom")}, op.CodeGitHubAPIFailed, []string{"boom"}},
		{"unreadable record", routeFixture{probe: absent(), invalid: []string{"the record is bad"}}, op.CodeWorkerMissing, []string{"the record is bad"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(profile.Env, "e2e")
			f := tc.f
			f.caller.Login, f.caller.ID = "me", 42
			useRoute(t, &f)
			rt := route(context.Background())
			n := rt.report
			if n.Path != PathWorker || n.Source != SourceGist || n.Error == nil || n.Error.Code != tc.code {
				t.Fatalf("report %+v %v", n, n.Error)
			}
			for _, s := range tc.says {
				if !strings.Contains(n.Error.Error(), s) {
					t.Errorf("%q lacks %q", n.Error, s)
				}
			}
		})
	}
}

func TestProfileStatusWithoutTheGhUser(t *testing.T) {
	setup(t, workerRoutes())
	t.Setenv(profile.Env, "e2e")
	useRoute(t, &routeFixture{callerErr: op.Errorf(op.CodeGitHubAPIFailed, "boom")})
	readHost = func(context.Context) op.HostReport { t.Error("earlier host read"); return op.HostReport{} }
	for _, view := range []string{"", "github.com/o/r"} {
		res := run(t, view)
		m := decodeRes(t, res)
		n := m["nibfin"].(map[string]any)
		if n["path"] != "worker" || n["source"] != "gist" || n["host"] != op.HostUnknown ||
			n["error"].(map[string]any)["code"] != op.CodeGitHubAPIFailed || n["hostError"].(map[string]any)["code"] != op.CodeGitHubAPIFailed {
			t.Errorf("%q: nibfin = %v", view, n)
		}
		if err := validate(compileSchema(t), outputOf(t, res)); err != nil {
			t.Errorf("%q schema: %v", view, err)
		}
	}
}
