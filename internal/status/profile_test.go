package status

import (
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

func TestProfileStatusWithoutTheGhUser(t *testing.T) {
	setup(t, workerRoutes())
	t.Setenv(profile.Env, "e2e")
	useRoute(t, &routeFixture{callerErr: op.Errorf(op.CodeGitHubAPIFailed, "boom")})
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
