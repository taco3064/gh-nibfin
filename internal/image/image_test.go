package image

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

const digest = "sha256:47e9f06d0000000000000000000000000000000000000000000000000000abcd"

// fakeRegistry serves GHCR's token endpoint and the main manifest.
type fakeRegistry struct {
	digest      string
	tokenStatus int
	headStatus  int
	sawAuth     string
	sawAccept   string
}

func (f *fakeRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/token":
		if r.URL.Query().Get("scope") != "repository:taco3064/nibfin:pull" || r.URL.Query().Get("service") != "ghcr.io" {
			http.Error(w, "bad scope", http.StatusBadRequest)
			return
		}
		if f.tokenStatus != 0 {
			w.WriteHeader(f.tokenStatus)
			return
		}
		w.Write([]byte(`{"token":"anon-pull"}`))
	case r.Method == http.MethodHead && r.URL.Path == "/v2/taco3064/nibfin/manifests/main":
		f.sawAuth, f.sawAccept = r.Header.Get("Authorization"), r.Header.Get("Accept")
		if f.headStatus != 0 {
			w.WriteHeader(f.headStatus)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.oci.image.index.v1+json")
		w.Header().Set("Docker-Content-Digest", f.digest)
	default:
		http.NotFound(w, r)
	}
}

type ghCall struct {
	stdout, stderr string
	err            error
	args           []string
}

func setup(t *testing.T, reg *fakeRegistry, gh *ghCall) {
	t.Helper()
	srv := httptest.NewServer(reg)
	t.Cleanup(srv.Close)
	oldReg, oldClient, oldExec := registry, httpClient, execGH
	t.Cleanup(func() { registry, httpClient, execGH = oldReg, oldClient, oldExec })
	// A gh that needs a login makes verify read the public attestations, which
	// this server does not have; a test that serves them replaces apiBase.
	oldBase := apiBase
	t.Cleanup(func() { apiBase = oldBase })
	apiBase = srv.URL
	registry, httpClient = srv.URL, srv.Client()
	execGH = func(_ context.Context, args ...string) (stdout, stderr bytes.Buffer, err error) {
		gh.args = args
		stdout.WriteString(gh.stdout)
		stderr.WriteString(gh.stderr)
		return stdout, stderr, gh.err
	}
}

func TestLatest(t *testing.T) {
	reg := &fakeRegistry{digest: digest}
	gh := &ghCall{stdout: `[{"verificationResult":{}}]` + "\n"}
	setup(t, reg, gh)
	ref, err := Latest(context.Background())
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if want := "ghcr.io/taco3064/nibfin@" + digest; ref != want {
		t.Errorf("Latest = %q, want %q", ref, want)
	}
	wantArgs := []string{
		"attestation", "verify", "oci://ghcr.io/taco3064/nibfin@" + digest,
		"--hostname", "github.com",
		"--repo", "taco3064/nibfin-core",
		"--signer-workflow", "taco3064/nibfin-core/.github/workflows/image.yml",
		"--source-ref", "refs/heads/main",
		"--deny-self-hosted-runners",
		"--format", "json",
	}
	if !slices.Equal(gh.args, wantArgs) {
		t.Errorf("gh args\n %q\nwant\n %q", gh.args, wantArgs)
	}
	if reg.sawAuth != "Bearer anon-pull" {
		t.Errorf("manifest request Authorization %q", reg.sawAuth)
	}
	for _, mt := range manifestTypes {
		if !strings.Contains(reg.sawAccept, mt) {
			t.Errorf("Accept %q lacks %s", reg.sawAccept, mt)
		}
	}
}

func TestLatestFailures(t *testing.T) {
	// A real exit status 4, from this test binary run as a helper process.
	helper := exec.Command(os.Args[0], "-test.run=^TestHelperExit4$")
	helper.Env = append(os.Environ(), "NIBFIN_TEST_EXIT4=1")
	exit4 := helper.Run()
	var exitErr *exec.ExitError
	if !errors.As(exit4, &exitErr) || exitErr.ExitCode() != 4 {
		t.Fatalf("helper exit: %v", exit4)
	}
	ok := `[{"verificationResult":{}}]`
	cases := map[string]struct {
		reg      fakeRegistry
		gh       ghCall
		code     string
		contains string
		noGH     bool
	}{
		"token refused": {reg: fakeRegistry{digest: digest, tokenStatus: 503}, gh: ghCall{stdout: ok}, code: op.CodeImageUnresolved, noGH: true},
		"tag missing":   {reg: fakeRegistry{digest: digest, headStatus: 404}, gh: ghCall{stdout: ok}, code: op.CodeImageUnresolved, noGH: true},
		"no digest":     {reg: fakeRegistry{}, gh: ghCall{stdout: ok}, code: op.CodeImageUnresolved, noGH: true},
		"bad digest":    {reg: fakeRegistry{digest: "sha256:ABC; rm -rf /"}, gh: ghCall{stdout: ok}, code: op.CodeImageUnresolved, noGH: true},
		"verify fails":  {reg: fakeRegistry{digest: digest}, gh: ghCall{stderr: "Error: verifying with issuer \"sigstore.dev\"\n", err: errors.New("gh execution failed: exit status 1")}, code: op.CodeImageUnverified, contains: `verifying with issuer "sigstore.dev"`},
		"not logged in": {reg: fakeRegistry{digest: digest}, gh: ghCall{stderr: "To get started with GitHub CLI, please run:  gh auth login\n", err: exit4}, code: op.CodeImageUnverified, contains: "gh auth login"},
		"silent exit 4": {reg: fakeRegistry{digest: digest}, gh: ghCall{err: exit4}, code: op.CodeImageUnverified, contains: "gh auth login"},
		"empty results": {reg: fakeRegistry{digest: digest}, gh: ghCall{stdout: "[]\n"}, code: op.CodeImageUnverified, contains: "no attestation"},
		"not json":      {reg: fakeRegistry{digest: digest}, gh: ghCall{stdout: "verified\n"}, code: op.CodeImageUnverified},
		"no output":     {reg: fakeRegistry{digest: digest}, gh: ghCall{}, code: op.CodeImageUnverified},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			reg, gh := c.reg, c.gh
			setup(t, &reg, &gh)
			ref, err := Latest(context.Background())
			if ref != "" {
				t.Errorf("returned %q despite the failure", ref)
			}
			if got := op.Code(err); got != c.code {
				t.Errorf("code %q (%v), want %s", got, err, c.code)
			}
			if c.contains != "" && (err == nil || !strings.Contains(err.Error(), c.contains)) {
				t.Errorf("error %v does not carry %q", err, c.contains)
			}
			if err != nil && strings.Contains(err.Error(), "anon-pull") {
				t.Errorf("error exposes the pull token: %v", err)
			}
			if c.noGH && gh.args != nil {
				t.Errorf("gh ran after a registry failure: %q", gh.args)
			}
		})
	}
}

// TestHelperExit4 exits with status 4 when run as the helper of
// TestLatestFailures.
func TestHelperExit4(t *testing.T) {
	if os.Getenv("NIBFIN_TEST_EXIT4") == "1" {
		os.Exit(4)
	}
}

// verifiedJSON is gh attestation verify's JSON for attestations whose
// signing certificates name commits as their Source Repository Digest.
func verifiedJSON(commits ...string) string {
	var entries []string
	for _, c := range commits {
		entries = append(entries, `{"attestation":{},"verificationResult":{"mediaType":"application/vnd.dev.sigstore.verificationresult+json;version=0.1","signature":{"certificate":{"sourceRepositoryURI":"https://github.com/taco3064/nibfin-core","sourceRepositoryDigest":"`+c+`"}}}}`)
	}
	return "[" + strings.Join(entries, ",") + "]\n"
}

func TestLatestRelease(t *testing.T) {
	const commit = "4ed4c16bff8600000000000000000000000000ab"
	reg := &fakeRegistry{digest: digest}
	gh := &ghCall{stdout: verifiedJSON(commit, commit)}
	setup(t, reg, gh)
	ref, got, err := LatestRelease(context.Background())
	if err != nil {
		t.Fatalf("LatestRelease: %v", err)
	}
	if ref != "ghcr.io/taco3064/nibfin@"+digest || got != commit {
		t.Errorf("LatestRelease = %q, %q", ref, got)
	}
	if !slices.Equal(gh.args, verifyArgs(ref)) {
		t.Errorf("gh args %q", gh.args)
	}
}

func TestLatestReleaseCommitFailures(t *testing.T) {
	const a, b = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	for name, c := range map[string]struct{ stdout, contains string }{
		"no verification result": {`[{"attestation":{}}]`, `source commit ""`},
		"no commit":              {`[{"verificationResult":{}}]`, `source commit ""`},
		"a short commit":         {verifiedJSON("4ed4c16"), `source commit "4ed4c16"`},
		"an upper-case commit":   {verifiedJSON(strings.ToUpper(a)), "not a full commit SHA"},
		"one entry without":      {verifiedJSON(a, ""), "attestation 2"},
		"two commits":            {verifiedJSON(a, b), "two source commits, " + a + " and " + b},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t, &fakeRegistry{digest: digest}, &ghCall{stdout: c.stdout})
			ref, commit, err := LatestRelease(context.Background())
			if ref != "" || commit != "" {
				t.Errorf("returned %q, %q despite the failure", ref, commit)
			}
			if op.Code(err) != op.CodeImageUnverified || !strings.Contains(err.Error(), c.contains) {
				t.Errorf("err = %v, want image_unverified with %q", err, c.contains)
			}
			// Latest, which status uses, does not need the commit.
			if _, err := Latest(context.Background()); err != nil {
				t.Errorf("Latest: %v", err)
			}
		})
	}
	t.Run("a verification failure", func(t *testing.T) {
		setup(t, &fakeRegistry{digest: digest}, &ghCall{stderr: "Error: no attestations\n", err: errors.New("exit status 1")})
		if _, _, err := LatestRelease(context.Background()); op.Code(err) != op.CodeImageUnverified || !strings.Contains(err.Error(), "no attestations") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a registry failure", func(t *testing.T) {
		setup(t, &fakeRegistry{digest: digest, headStatus: 404}, &ghCall{stdout: verifiedJSON(a)})
		if _, _, err := LatestRelease(context.Background()); op.Code(err) != op.CodeImageUnresolved {
			t.Errorf("err = %v", err)
		}
	})
}

func pin(t *testing.T, v string) {
	t.Helper()
	old := pinnedDigest
	pinnedDigest = v
	t.Cleanup(func() { pinnedDigest = old })
}

func TestPinnedDigest(t *testing.T) {
	commit := strings.Repeat("c", 40)
	// The registry serves a different main digest and would fail the test if
	// asked: a pinned build never reads the main tag.
	reg := &fakeRegistry{digest: "sha256:" + strings.Repeat("9", 64), headStatus: 500, tokenStatus: 500}
	gh := &ghCall{stdout: `[{"verificationResult":{"signature":{"certificate":{"sourceRepositoryDigest":"` + commit + `"}}}}]`}
	setup(t, reg, gh)
	pin(t, digest)
	if Pinned() != digest {
		t.Errorf("Pinned = %q", Pinned())
	}
	ref, gotCommit, err := LatestRelease(context.Background())
	if err != nil {
		t.Fatalf("LatestRelease: %v", err)
	}
	if want := "ghcr.io/taco3064/nibfin@" + digest; ref != want || gotCommit != commit {
		t.Errorf("got %q %q, want %q %q", ref, gotCommit, want, commit)
	}
	want := verifyArgs("ghcr.io/taco3064/nibfin@" + digest)
	if !slices.Equal(gh.args, want) || !slices.Contains(gh.args, "refs/heads/main") {
		t.Errorf("gh args %q, want %q", gh.args, want)
	}
	if ref, err := Latest(context.Background()); err != nil || ref != "ghcr.io/taco3064/nibfin@"+digest {
		t.Errorf("Latest = %q, %v", ref, err)
	}
}

func TestPinnedDigestMalformed(t *testing.T) {
	reg := &fakeRegistry{digest: digest}
	gh := &ghCall{stdout: `[{"verificationResult":{}}]`}
	setup(t, reg, gh)
	pin(t, "sha256:ABC; rm -rf /")
	_, err := Latest(context.Background())
	if op.Code(err) != op.CodeImageUnresolved {
		t.Fatalf("code = %q, err %v", op.Code(err), err)
	}
	if gh.args != nil || reg.sawAuth != "" {
		t.Errorf("a malformed pin made a gh or registry call: %q %q", gh.args, reg.sawAuth)
	}
}

func TestPinnedDigestUnverified(t *testing.T) {
	setup(t, &fakeRegistry{}, &ghCall{stderr: "no attestations", err: errors.New("exit status 1")})
	pin(t, digest)
	if _, err := Latest(context.Background()); op.Code(err) != op.CodeImageUnverified {
		t.Fatalf("code = %q, err %v", op.Code(err), err)
	}
}
