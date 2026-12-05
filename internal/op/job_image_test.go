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
// the image in nibfin-host's settings and never asks for a repository's.
func TestLoginRunsTheNibfinHostImage(t *testing.T) {
	repos := recordResolver(t, otherImage)
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loginWorks: true, imageExit: 1}
	useLoginHost(t, f, "claude")
	in := &recInteract{}
	_, r, err := Run(context.Background(), Login(LoginParams{Provider: "claude", Interact: in}), nil)
	if err != nil {
		t.Fatalf("Run: %v (steps %+v)", err, in.steps)
	}
	if len(*repos) != 0 {
		t.Errorf("a repository's image was resolved: %q", *repos)
	}
	if n := imageArgs(t, f.calls, testImage); n < 3 {
		t.Errorf("%d image calls: %q", n, f.calls)
	}
	if want := map[string]any{"claude": map[string]bool{"loggedIn": true}}; !reflect.DeepEqual(r["providers"], want) {
		t.Errorf("result = %v", r)
	}
}

// Settings without an image end the login before any podman image call or
// container; nothing falls back to a tag.
func TestLoginStopsWhenTheImageIsUnresolved(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"codex": true}}
	useLoginHost(t, f)
	f.hostLines = []string{profileLine("42", `{"user":42,"providers":{"codex":{"slots":1}}}`)}
	in := &recInteract{}
	_, _, err := Run(context.Background(), Login(LoginParams{Provider: "codex", Interact: in}), nil)
	if Code(err) != CodeImageUnresolved || !strings.Contains(err.Error(), "name no image; run gh nibfin runner add") {
		t.Fatalf("err = %v", err)
	}
	if n := imageArgs(t, f.calls, ""); n != 0 {
		t.Errorf("podman image calls without an image: %q", f.calls)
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
