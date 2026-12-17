package op

import (
	"context"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

var digestRef = regexp.MustCompile(`^ghcr\.io/taco3064/nibfin@sha256:[0-9a-f]{64}$`)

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
// the image in nibfin-host's settings.
func TestLoginRunsTheNibfinHostImage(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loginWorks: true, imageExit: 1}
	useLoginHost(t, f, "claude")
	in := &recInteract{}
	_, r, err := Run(context.Background(), Login(LoginParams{Provider: "claude", Interact: in}), nil)
	if err != nil {
		t.Fatalf("Run: %v (steps %+v)", err, in.steps)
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
	f := &fakeHost{volumes: map[string]bool{"claude": true}}
	useLoginHost(t, f)
	f.hostLines = []string{profileLine("42", `{"user":42,"providers":{"claude":{"slots":1}}}`)}
	in := &recInteract{}
	_, _, err := Run(context.Background(), Login(LoginParams{Provider: "claude", Interact: in}), nil)
	if Code(err) != CodeImageUnresolved || !strings.Contains(err.Error(), "name no image; run gh nibfin station add") {
		t.Fatalf("err = %v", err)
	}
	if n := imageArgs(t, f.calls, ""); n != 0 {
		t.Errorf("podman image calls without an image: %q", f.calls)
	}
}
