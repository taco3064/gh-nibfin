package image

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// exit4 is a real exit status 4, gh's own when it has no login.
func exit4(t *testing.T) error {
	t.Helper()
	helper := exec.Command(os.Args[0], "-test.run=^TestHelperExit4$")
	helper.Env = append(os.Environ(), "NIBFIN_TEST_EXIT4=1")
	err := helper.Run()
	if !needsLogin(err) {
		t.Fatalf("helper exit: %v", err)
	}
	return err
}

// publicAPI serves GitHub's attestations of the digest and sends the retries'
// waits and lines nowhere.
func publicAPI(t *testing.T, status int, body string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/taco3064/nibfin-core/attestations/"+digest || r.Header.Get("Authorization") != "" {
			t.Errorf("request %s with %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	oldBase, oldSleep, oldLog := apiBase, ghretry.Sleep, ghretry.Log
	t.Cleanup(func() { apiBase, ghretry.Sleep, ghretry.Log = oldBase, oldSleep, oldLog })
	apiBase, ghretry.Log = srv.URL, io.Discard
	ghretry.Sleep = func(context.Context, time.Duration) error { return nil }
}

// signedOut makes gh exit 4 without --bundle and answer with second with it,
// after setup.
func signedOut(t *testing.T, stderr string, second ghCall) (files *[]string, bundles *[]string) {
	t.Helper()
	status4 := exit4(t)
	files, bundles = new([]string), new([]string)
	execGH = func(_ context.Context, args ...string) (stdout, errOut bytes.Buffer, err error) {
		i := slices.Index(args, "--bundle")
		if i < 0 {
			errOut.WriteString(stderr)
			return stdout, errOut, status4
		}
		if !slices.Equal(args[:i], verifyArgs(Repository+"@"+digest)) {
			t.Errorf("args %q", args)
		}
		b, _ := os.ReadFile(args[i+1])
		*files, *bundles = append(*files, args[i+1]), append(*bundles, string(b))
		stdout.WriteString(second.stdout)
		errOut.WriteString(second.stderr)
		return stdout, errOut, second.err
	}
	return files, bundles
}

const publicAnswer = `{"attestations":[{"bundle":{"a": 1}},{"bundle":{"b":2}}]}`

func TestVerifyWithoutSignIn(t *testing.T) {
	setup(t, &fakeRegistry{digest: digest}, &ghCall{})
	publicAPI(t, http.StatusOK, publicAnswer)
	files, bundles := signedOut(t, "run gh auth login\n", ghCall{stdout: verifiedJSON(strings.Repeat("a", 40))})
	ref, err := Latest(context.Background())
	if err != nil || ref != Repository+"@"+digest {
		t.Fatalf("%q %v", ref, err)
	}
	if len(*bundles) != 1 || (*bundles)[0] != "{\"a\":1}\n{\"b\":2}\n" || !strings.HasSuffix((*files)[0], ".jsonl") {
		t.Errorf("files %q bundles %q", *files, *bundles)
	}
	if _, err := os.Stat((*files)[0]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file is kept: %v", err)
	}

	// A refused verification is still unverified, with that run's message.
	signedOut(t, "run gh auth login\n", ghCall{stderr: "Error: no matching workflow\n", err: errors.New("exit status 1")})
	if _, err := Latest(context.Background()); op.Code(err) != op.CodeImageUnverified || !strings.Contains(err.Error(), "no matching workflow") {
		t.Errorf("%v", err)
	}
}

func TestVerifyWithoutSignInReadFails(t *testing.T) {
	for name, c := range map[string]struct {
		status       int
		body, stderr string
		want         []string
	}{
		"gh's message": {404, `{}`, "run gh auth login\n", []string{"run gh auth login", "404"}},
		"silent gh":    {500, `{}`, "", []string{"gh is not logged in; run gh auth login", "500"}},
		"none":         {200, `{"attestations":[]}`, "", []string{"gh auth login", "none with a bundle"}},
		"not json":     {200, `nope`, "", []string{"gh auth login", "read the public attestations"}},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t, &fakeRegistry{digest: digest}, &ghCall{})
			publicAPI(t, c.status, c.body)
			files, _ := signedOut(t, c.stderr, ghCall{})
			_, err := Latest(context.Background())
			if op.Code(err) != op.CodeImageUnverified || len(*files) != 0 {
				t.Fatalf("%v %q", err, *files)
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%v lacks %q", err, w)
				}
			}
		})
	}
}
