package op

import (
	"context"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// otherImage is a Jobs' image other than testImage, so a test sees that the
// resolver's value, not a default, reaches podman.
const otherImage = "ghcr.io/taco3064/nibfin@sha256:9b25fbda599df995b773b9b73f64fea8da9a9f5b4a84587c0df114b53d171808"

var digestRef = regexp.MustCompile(`^ghcr\.io/taco3064/nibfin@sha256:[0-9a-f]{64}$`)

// recordResolver makes the resolver return ref and record the repositories
// it was asked for.
func recordResolver(t *testing.T, ref string) *[]string {
	t.Helper()
	var repos []string
	useJobImage(t, func(_ context.Context, repo string) (string, error) {
		repos = append(repos, repo)
		return ref, nil
	})
	return &repos
}

// imageArgs returns the image argument of every podman pull, image exists
// and run call, and fails on any image-like argument that is not want.
func imageArgs(t *testing.T, calls [][]string, want string) int {
	t.Helper()
	n := 0
	for _, c := range calls {
		var img string
		switch {
		case c[0] == "pull", c[0] == "image" && c[1] == "exists":
			img = c[len(c)-1]
		case c[0] == "run":
			for _, a := range c {
				if strings.HasPrefix(a, "ghcr.io/") {
					img = a
				}
			}
		default:
			continue
		}
		n++
		if img != want || !digestRef.MatchString(img) || strings.Contains(img, ":main") {
			t.Errorf("podman %q runs image %q, want %q", c, img, want)
		}
	}
	return n
}

// gh nibfin login (and the Dashboard, which calls the same operation) runs
// the image of the Jobs of the Runners' repository, resolved once.
func TestLoginRunsTheJobsImage(t *testing.T) {
	repos := recordResolver(t, otherImage)
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loginWorks: true, imageExit: 1}
	useHost(t, f)
	in := &recInteract{}
	_, r, err := Run(context.Background(), Login(LoginParams{Provider: "claude", Interact: in}), nil)
	if err != nil {
		t.Fatalf("Run: %v (steps %+v)", err, in.steps)
	}
	if !reflect.DeepEqual(*repos, []string{"github.com/o/r"}) {
		t.Errorf("resolved for %q, want once for github.com/o/r", *repos)
	}
	if n := imageArgs(t, f.calls, otherImage); n < 3 {
		t.Errorf("%d image calls: %q", n, f.calls)
	}
	if want := map[string]any{"claude": map[string]bool{"loggedIn": true}}; !reflect.DeepEqual(r["providers"], want) {
		t.Errorf("result = %v", r)
	}
}

// runner add's first login runs before any Runner exists: the image is the
// one of the current directory's repository, the repository runner add
// registers to, and it is resolved once across Plan, Apply and ReadBack.
func TestRunnerAddFirstLoginRunsTheJobsImage(t *testing.T) {
	repos := recordResolver(t, otherImage)
	f := &fakeHost{slots: map[string]*fakeSlot{}, loginWorks: true, imageExit: 1}
	useRunnerHost(t, f)
	in := &recInteract{}
	p, _, err := Run(context.Background(), RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1, Interact: in}), &yes{})
	if err != nil {
		t.Fatalf("Run: %v (events %v)", err, f.events)
	}
	if p.Repo != "github.com/cur/repo" || !reflect.DeepEqual(*repos, []string{"github.com/cur/repo"}) {
		t.Errorf("plan repo %q, resolved for %q", p.Repo, *repos)
	}
	var logins, checks int
	for _, c := range f.calls {
		if c[0] == "run" && flag(c, "--name") == "nibfin-login-claude" {
			logins++
		}
		if c[0] == "run" && flag(c, "--name") == "nibfin-check-claude" {
			checks++
		}
	}
	if logins != 1 || checks != 1 {
		t.Errorf("%d logins, %d checks: %q", logins, checks, f.calls)
	}
	imageArgs(t, f.calls, otherImage)
}

// runner add with Runners resolves the image of their repository, also for
// the check its Plan runs.
func TestRunnerAddLoginCheckRunsTheRunnersImage(t *testing.T) {
	repos := recordResolver(t, otherImage)
	f := &fakeHost{probe: strings.Replace(defaultProbe, "linger 0", "linger 1", 1),
		volumes: map[string]bool{"nibfin-tools": true, "claude": true}, loggedIn: map[string]bool{"claude": true}}
	f.slots = map[string]*fakeSlot{"claude-1": {configured: true, unit: true, enabled: true, name: "a", url: "https://ghe.example/o/r"}}
	useRunnerHost(t, f)
	op := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1})
	if _, err := op.Plan(context.Background()); err != nil {
		t.Fatalf("plan: %v", err)
	}
	// The read-back checks the login again with the image Plan resolved;
	// its own outcome does not matter here.
	_, _ = op.ReadBack(context.Background(), Plan{})
	if !reflect.DeepEqual(*repos, []string{"ghe.example/o/r"}) {
		t.Errorf("resolved for %q, want once for ghe.example/o/r", *repos)
	}
	if n := imageArgs(t, f.calls, otherImage); n == 0 {
		t.Errorf("no image call: %q", f.calls)
	}
}

// A digest that cannot be resolved ends the login before any podman image
// call or container; nothing falls back to a tag.
func TestLoginStopsWhenTheImageIsUnresolved(t *testing.T) {
	useJobImage(t, func(_ context.Context, repo string) (string, error) {
		return "", Errorf(CodeRepoUnreadable, "read .github/workflows/nibfin-job.yml of %s: boom", repo)
	})
	f := &fakeHost{volumes: map[string]bool{"codex": true}}
	useHost(t, f)
	in := &recInteract{}
	_, _, err := Run(context.Background(), Login(LoginParams{Provider: "codex", Interact: in}), nil)
	if Code(err) != CodeRepoUnreadable || !strings.Contains(err.Error(), "nibfin-job.yml of github.com/o/r") {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(kinds(in.steps), []string{StepFailed}) || in.steps[0].Message != err.Error() {
		t.Errorf("steps = %+v", in.steps)
	}
	if n := imageArgs(t, f.calls, ""); n != 0 {
		t.Errorf("podman image calls after a failed resolve: %q", f.calls)
	}
}

func TestLoginCheckStopsWhenTheImageIsUnresolved(t *testing.T) {
	useJobImage(t, nil)
	claude, _ := lookupProvider("claude")
	f := &fakeHost{loggedIn: map[string]bool{"claude": true}}
	_, err := (&login{host: f}).check(context.Background(), claude)
	if Code(err) != CodeImageUnresolved || !strings.Contains(err.Error(), "github.com/cur/repo") {
		t.Errorf("err = %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("podman calls = %q", f.calls)
	}
	// A conflict between the Runners' repositories is runner_repo_conflict.
	f = &fakeHost{slots: map[string]*fakeSlot{
		"claude-1": {configured: true, name: "a", url: "https://github.com/o/a"},
		"codex-1":  {configured: true, name: "b", url: "https://github.com/o/b"},
	}}
	if _, err := (&login{host: f}).imageRef(context.Background()); Code(err) != CodeRunnerRepoConflict {
		t.Errorf("conflict: %v", err)
	}
}

// status's check runs the image of the Runners' repository without a pull;
// without that image a provider with a volume reports the error.
func TestReadHostChecksTheJobsImage(t *testing.T) {
	repos := recordResolver(t, otherImage)
	f := &fakeHost{volumes: map[string]bool{"claude": true, "codex": true}, loggedIn: map[string]bool{"claude": true}}
	useRunnerHost(t, f)
	rep := ReadHost(context.Background())
	want := []ProviderReport{{Provider: "claude", LoggedIn: true}, {Provider: "codex"}}
	if !reflect.DeepEqual(rep.Providers, want) {
		t.Errorf("providers = %+v", rep.Providers)
	}
	if !reflect.DeepEqual(*repos, []string{"github.com/o/r"}) {
		t.Errorf("resolved for %q, want once for github.com/o/r", *repos)
	}
	if n := imageArgs(t, f.calls, otherImage); n != 2 {
		t.Errorf("%d image calls: %q", n, f.calls)
	}
	for _, c := range f.calls {
		if c[0] == "pull" || c[0] == "image" {
			t.Errorf("status pulled: %q", c)
		}
	}

	useJobImage(t, func(context.Context, string) (string, error) {
		return "", Errorf(CodeImageUnverified, "attestation failed")
	})
	f.calls = nil
	rep = ReadHost(context.Background())
	for _, p := range rep.Providers {
		if p.Error == nil || p.Error.Code != CodeImageUnverified || p.LoggedIn {
			t.Errorf("provider = %+v", p)
		}
	}
	if n := imageArgs(t, f.calls, ""); n != 0 {
		t.Errorf("checks ran: %q", f.calls)
	}

	// Without Runners there is no repository to read the image from.
	f.slots = map[string]*fakeSlot{}
	rep = ReadHost(context.Background())
	if e := rep.Providers[0].Error; e == nil || e.Code != CodeImageUnresolved || !strings.Contains(e.Error(), "repository of the Runners") {
		t.Errorf("no runners: %+v", rep.Providers[0])
	}
}
