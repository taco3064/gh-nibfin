package status

import (
	"context"
	"errors"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	ws "github.com/taco3064/gh-nibfin/internal/setup"
)

// status of a station limited to named repositories reads nothing with a
// GitHub account, whether gh is signed in as anyone or not at all.
func TestLimitedStationStatus(t *testing.T) {
	for name, signIn := range map[string]func(fx *fixture){
		"no sign-in": func(*fixture) {
			newREST = func(string) (ws.RESTClient, error) { return nil, errors.New("no token") }
		},
		"the station's user": func(*fixture) {},
		"another account":    func(fx *fixture) { fx.route.caller = op.Caller{Login: "other", ID: 7} },
	} {
		for _, view := range []string{"", "github.com/o/r"} {
			t.Run(name+" "+view, func(t *testing.T) {
				fx := setup(t, workerRoutes())
				w := &fakeWorker{url: hostWorkerURL, buildErr: errors.New("unreachable")}
				fx.route.gist = []nibfinWorker{w}
				probe := &fakeProbe{state: op.HostPresent, report: presentHost()}
				signIn(fx)
				findLimited = func(context.Context) op.LimitedStation {
					return op.LimitedStation{Found: true, User: 42, Installation: 77}
				}
				probeHost = func(_ context.Context, user int64) nibfinProbe {
					if user != 42 {
						t.Errorf("probe for user %d", user)
					}
					return probe
				}
				readCaller = func(context.Context) (op.Caller, error) {
					t.Error("read the gh user")
					return op.Caller{}, nil
				}
				res := run(t, view)
				if len(fx.gh.gets) != 0 || len(fx.graph.hosts) != 0 || probe.keyReads != 0 || len(w.keys)+len(w.userReads)+len(w.exclusionReads) != 0 {
					t.Errorf("read %v %v, keys %d", fx.gh.gets, fx.graph.hosts, probe.keyReads)
				}
				m := decodeRes(t, res)
				n := m["nibfin"].(map[string]any)
				wr := n["workers"].([]any)[0].(map[string]any)
				if n["limited"] != true || n["source"] != "host" || n["note"] != limitedNote || n["buildError"] == nil || wr["installation"] != float64(77) || wr["url"] != hostWorkerURL {
					t.Errorf("nibfin %v", n)
				}
				parts := []any{m["nibfinReposError"], wr["reposError"], wr["queueError"], wr["statusError"]}
				if view == "" {
					parts = append(parts, m["userError"], m["issuesError"])
				} else {
					parts = append(parts, m["issuesError"], m["permissionError"], m["registeredError"], m["lastJobError"])
					if v, ok := m["permission"]; !ok || v != nil {
						t.Errorf("permission %v", v)
					}
				}
				for i, p := range parts {
					e, _ := p.(map[string]any)
					if e["code"] != op.CodeAuthUnavailable || e["message"] != limitedUnread {
						t.Errorf("part %d: %v", i, p)
					}
				}
				if err := validate(compileSchema(t), outputOf(t, res)); err != nil {
					t.Errorf("schema: %v", err)
				}
				if got := ReadNibfin(context.Background()); !got.Limited || got.Note != limitedNote || len(got.Workers) != 1 {
					t.Errorf("ReadNibfin %+v", got)
				}
			})
		}
	}
}
