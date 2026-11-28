package jobimage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/templates"
)

const (
	pinned    = "ghcr.io/taco3064/nibfin@sha256:8d092c13e278893e2e580ae639cc9ad774ce9b56f37b3306ee754c0a5723149e"
	latestRef = "ghcr.io/taco3064/nibfin@sha256:9b25fbda599df995b773b9b73f64fea8da9a9f5b4a84587c0df114b53d171808"
	jobPath   = "repos/o/r/contents/.github/workflows/nibfin-job.yml"
)

// fakeREST answers the contents request of nibfin-job.yml with body, or
// with err.
type fakeREST struct {
	body  string
	err   error
	paths []string
}

func (f *fakeREST) DoWithContext(_ context.Context, method, path string, _ io.Reader, resp any) error {
	f.paths = append(f.paths, method+" "+path)
	if f.err != nil {
		return f.err
	}
	b, _ := json.Marshal(map[string]string{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(f.body))})
	return json.Unmarshal(b, resp)
}

// useFakes replaces the client and the latest image lookup; latest counts
// its calls.
func useFakes(t *testing.T, c *fakeREST, ref string, latestErr error) (hosts *[]string, latestCalls *int) {
	t.Helper()
	oldREST, oldLatest := newREST, latest
	t.Cleanup(func() { newREST, latest = oldREST, oldLatest })
	hosts, latestCalls = &[]string{}, new(int)
	newREST = func(host string) (templates.RESTClient, error) { *hosts = append(*hosts, host); return c, nil }
	latest = func(context.Context) (string, error) { *latestCalls++; return ref, latestErr }
	return hosts, latestCalls
}

func job(lines ...string) string {
	return "jobs:\n  run:\n    env:\n" + strings.Join(lines, "\n") + "\n"
}

func TestResolvePinned(t *testing.T) {
	c := &fakeREST{body: job("      IMAGE_REF: " + pinned)}
	hosts, calls := useFakes(t, c, latestRef, nil)
	ref, err := Resolve(context.Background(), "ghe.example/o/r")
	if err != nil || ref != pinned {
		t.Fatalf("Resolve = %q, %v", ref, err)
	}
	if *calls != 0 || len(*hosts) != 1 || (*hosts)[0] != "ghe.example" {
		t.Errorf("latest calls %d, hosts %q", *calls, *hosts)
	}
	// The default branch: no ref in the query.
	if len(c.paths) != 1 || c.paths[0] != "GET "+jobPath {
		t.Errorf("paths = %q", c.paths)
	}
}

// Without nibfin-job.yml the image is the one init would pin.
func TestResolveWithoutJobWorkflow(t *testing.T) {
	c := &fakeREST{err: &api.HTTPError{StatusCode: http.StatusNotFound}}
	_, calls := useFakes(t, c, latestRef, nil)
	ref, err := Resolve(context.Background(), "github.com/o/r")
	if err != nil || ref != latestRef || *calls != 1 {
		t.Fatalf("Resolve = %q, %v (latest calls %d)", ref, err, *calls)
	}
}

func TestResolveLatestFails(t *testing.T) {
	c := &fakeREST{err: &api.HTTPError{StatusCode: http.StatusNotFound}}
	for _, tc := range []struct {
		err  error
		code string
	}{
		{op.Errorf(op.CodeImageUnverified, "attestation rejected"), op.CodeImageUnverified},
		{op.Errorf(op.CodeImageUnresolved, "GHCR main unreachable"), op.CodeImageUnresolved},
		{errors.New("plain"), op.CodeImageUnresolved},
	} {
		useFakes(t, c, "", tc.err)
		ref, err := Resolve(context.Background(), "github.com/o/r")
		if ref != "" || op.Code(err) != tc.code || !strings.Contains(err.Error(), "github.com/o/r has no .github/workflows/nibfin-job.yml yet; resolving the image init would pin: ") || !strings.Contains(err.Error(), tc.err.Error()) {
			t.Errorf("%v: %q, %v (%s)", tc.err, ref, err, op.Code(err))
		}
	}
}

func TestResolveBadPin(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"none":  {job("      OTHER: x"), "has no IMAGE_REF line"},
		"two":   {job("      IMAGE_REF: "+pinned, "      IMAGE_REF: "+latestRef), "has 2 IMAGE_REF lines"},
		"tag":   {job("      IMAGE_REF: ghcr.io/taco3064/nibfin:main"), `IMAGE_REF "ghcr.io/taco3064/nibfin:main" in`},
		"other": {job("      IMAGE_REF: ghcr.io/evil/nibfin@sha256:" + strings.Repeat("a", 64)), "is not ghcr.io/taco3064/nibfin@sha256:<digest>"},
	} {
		c := &fakeREST{body: tc.body}
		_, calls := useFakes(t, c, latestRef, nil)
		ref, err := Resolve(context.Background(), "github.com/o/r")
		if ref != "" || op.Code(err) != op.CodeImageUnresolved || !strings.Contains(err.Error(), tc.want) ||
			!strings.Contains(err.Error(), ".github/workflows/nibfin-job.yml of github.com/o/r") || *calls != 0 {
			t.Errorf("%s: %q, %v (latest calls %d)", name, ref, err, *calls)
		}
	}
}

func TestResolveReadFails(t *testing.T) {
	c := &fakeREST{err: &api.HTTPError{StatusCode: http.StatusForbidden, Message: "denied"}}
	_, calls := useFakes(t, c, latestRef, nil)
	ref, err := Resolve(context.Background(), "github.com/o/r")
	if ref != "" || op.Code(err) != op.CodeRepoUnreadable || !strings.Contains(err.Error(), "read .github/workflows/nibfin-job.yml of github.com/o/r") || *calls != 0 {
		t.Errorf("Resolve = %q, %v", ref, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Resolve(ctx, "github.com/o/r"); op.Code(err) != op.CodeCancelled {
		t.Errorf("cancelled: %v", err)
	}
}

func TestResolveClientAndRepoErrors(t *testing.T) {
	if _, err := Resolve(context.Background(), "nohost"); op.Code(err) != op.CodeInvalidRepo {
		t.Errorf("bad repo: %v", err)
	}
	oldREST := newREST
	t.Cleanup(func() { newREST = oldREST })
	newREST = func(string) (templates.RESTClient, error) { return nil, errors.New("no token") }
	if _, err := Resolve(context.Background(), "github.com/o/r"); op.Code(err) != op.CodeAuthUnavailable || !strings.Contains(err.Error(), "github.com") {
		t.Errorf("client: %v", err)
	}
}
