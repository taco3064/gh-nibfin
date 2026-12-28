package upgrade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

const (
	newRef       = "ghcr.io/taco3064/nibfin@sha256:new"
	latestCommit = "1111111111111111111111111111111111111111"
)

// fakeNibfinHost is this host's nibfin-host.
type fakeNibfinHost struct {
	image   string
	present bool
	pulls   int
	applied []string
	failRB  error
	// removed is a nibfin-host station remove took to 0 slots.
	removed bool
	stale   bool
	staleE  error
}

func (h *fakeNibfinHost) Stale() (bool, error) { return h.stale, h.staleE }

func (h *fakeNibfinHost) Describe() string { return "fake host" }
func (h *fakeNibfinHost) Installed() bool  { return !h.removed }
func (h *fakeNibfinHost) ImagePresent(context.Context, string) (bool, error) {
	return h.present, nil
}
func (h *fakeNibfinHost) Pull(context.Context, string) error { h.pulls++; h.present = true; return nil }
func (h *fakeNibfinHost) Plan(_ context.Context, ref string) ([]op.Step, error) {
	return []op.Step{{ID: "service", Action: "restart", Target: "nibfin-host-42.service", NoChange: h.image == ref}}, nil
}
func (h *fakeNibfinHost) Apply(_ context.Context, steps []op.Step) error {
	for _, s := range steps {
		h.applied = append(h.applied, s.ID)
	}
	h.image = newRef
	return nil
}
func (h *fakeNibfinHost) ReadBack(_ context.Context, checks *op.Checks, r op.Result) error {
	checks.Set(op.Step{ID: "service", Action: "restart", Target: "nibfin-host-42.service"}, h.image == newRef, h.image, "old image")
	return h.failRB
}

type fakeSide struct {
	accErr, hostErr error
	host            *fakeNibfinHost
	pending         []string
	pendingErr      error
}

func (s *fakeSide) Pending(context.Context) ([]string, error) { return s.pending, s.pendingErr }

func (s *fakeSide) Account(context.Context) (caller, error) {
	return caller{ID: 42, Login: "Octo"}, s.accErr
}

func (s *fakeSide) Host(context.Context, int64) (nibfinHost, error) {
	if s.host == nil {
		return nil, s.hostErr
	}
	return s.host, s.hostErr
}

func useSide(t *testing.T, s *fakeSide) {
	t.Helper()
	oldSide, oldLatest, oldLimited := newSide, latestImage, findLimited
	findLimited = func(context.Context) op.LimitedStation { return op.LimitedStation{} }
	t.Cleanup(func() { findLimited = oldLimited })
	newSide = func() (side, error) { return s, nil }
	latestImage = func(context.Context) (string, string, error) { return newRef, latestCommit, nil }
	t.Cleanup(func() { newSide, latestImage = oldSide, oldLatest })
}

// confirm accepts every plan and records that it was asked.
type confirm struct {
	asked bool
	plan  op.Plan
}

func (c *confirm) Confirm(p op.Plan) (bool, error) { c.asked, c.plan = true, p; return true, nil }

func runHosted(t *testing.T, p Params) (*confirm, op.Plan, op.Result, error) {
	t.Helper()
	c := &confirm{}
	pl, r, err := op.Run(context.Background(), New(p), c)
	return c, pl, r, err
}

func TestUpgradeTheHost(t *testing.T) {
	h := &fakeNibfinHost{image: "old"}
	useSide(t, &fakeSide{host: h, pending: []string{"acme has not accepted actions: write"}})
	c, p, r, err := runHosted(t, Params{Repo: "o/r"})
	if err != nil {
		t.Fatalf("upgrade: %v %v", err, r)
	}
	var ids []string
	for _, st := range p.Steps {
		ids = append(ids, st.ID)
	}
	if strings.Join(ids, " ") != "image service" || !c.asked || h.pulls != 1 || len(h.applied) != 1 {
		t.Errorf("plan %v, host %+v", ids, h)
	}
	notes := strings.Join(p.Notes, "\n")
	for _, want := range []string{"-R o/r is not used", "has not accepted actions: write"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %q: %s", want, notes)
		}
	}
	for _, it := range r[op.ResultItems].([]op.Check) {
		if !it.Confirmed {
			t.Errorf("item %+v", it)
		}
	}
	// Up to date: nothing is written.
	h.applied, h.pulls = nil, 0
	c, p, _, err = runHosted(t, Params{})
	if err != nil || c.asked || !p.ReadOnly || h.pulls != 0 || len(h.applied) != 0 {
		t.Errorf("up to date: %v asked %v plan %+v", err, c.asked, p)
	}
}

// Without an installed nibfin-host upgrade only reads and says so.
func TestUpgradeWithoutAHost(t *testing.T) {
	for name, h := range map[string]*fakeNibfinHost{"none": nil, "0 slots": {removed: true}} {
		useSide(t, &fakeSide{host: h, pending: []string{"pending note"}})
		c, p, r, err := runHosted(t, Params{})
		if err != nil || !p.ReadOnly || c.asked || len(p.Steps) != 0 {
			t.Fatalf("%s: %v %+v", name, err, p)
		}
		notes := strings.Join(r[op.ResultNotes].([]string), "\n")
		for _, want := range []string{"no station", "gh nibfin station add", "pending note"} {
			if !strings.Contains(notes, want) {
				t.Errorf("%s: notes lack %q: %s", name, want, notes)
			}
		}
		if h != nil && (h.pulls != 0 || len(h.applied) != 0) {
			t.Errorf("%s: wrote %+v", name, h)
		}
	}
}

// A station from before the shared Worker is not updated: station add moves it.
func TestUpgradeRefusesAStaleStation(t *testing.T) {
	h := &fakeNibfinHost{image: "old", stale: true}
	useSide(t, &fakeSide{host: h})
	if _, _, _, err := runHosted(t, Params{}); op.Code(err) != op.CodeInvalidArgument || !strings.Contains(err.Error(), "gh nibfin station add") || h.pulls != 0 || len(h.applied) != 0 {
		t.Errorf("stale: %v %+v", err, h)
	}
	h.stale, h.staleE = false, errors.New("bad settings")
	if _, err := New(Params{}).Plan(context.Background()); !errors.Is(err, h.staleE) {
		t.Errorf("unreadable: %v", err)
	}
}

// Pending names, with the stored token only, what each installation has yet to
// accept.
func TestPending(t *testing.T) {
	ctx := context.Background()
	t.Setenv(profile.Env, "")
	dir := t.TempDir()
	oldDir, oldTransport := appauth.ConfigDir, nibfinapp.HTTPClient.Transport
	t.Cleanup(func() { appauth.ConfigDir, nibfinapp.HTTPClient.Transport = oldDir, oldTransport })
	appauth.ConfigDir = func() (string, error) { return dir, nil }
	requests := 0
	nibfinapp.HTTPClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.Header.Get("Authorization") != "Bearer ghu_stored" {
			t.Errorf("authorization %q", r.Header.Get("Authorization"))
		}
		var body any = map[string]any{"installations": []any{
			map[string]any{"id": 5, "account": map[string]string{"login": "acme"}},
		}, "complete": true}
		if r.URL.Path == "/installed" {
			body = map[string]any{"installed": true, "installation": map[string]any{"id": 5, "repository_selection": "all"},
				"pending": map[string]any{"permissions": map[string]string{"actions": "write"}}, "accept_url": "https://github.com/accept"}
		}
		b, _ := json.Marshal(body)
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	s := realSide{gh: userREST{}}

	notes, err := s.Pending(ctx)
	if err != nil || len(notes) != 1 || !strings.Contains(notes[0], "gh nibfin setup") || requests != 0 {
		t.Fatalf("no token: %v %v", notes, err)
	}
	token, _ := json.Marshal(map[string]any{"client_id": nibfinapp.Current().ClientID, "user_id": 42, "login": "Octo",
		"access_token": "ghu_stored", "access_expires_at": time.Now().Add(time.Hour)})
	file := filepath.Join(dir, "nibfin", "auth", "42.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, token, 0o600); err != nil {
		t.Fatal(err)
	}
	notes, err = s.Pending(ctx)
	if err != nil || len(notes) != 1 || !strings.Contains(notes[0], "acme has not accepted actions: write") || !strings.Contains(notes[0], "https://github.com/accept") {
		t.Errorf("pending: %v %v", notes, err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUpgradeFailures(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	for name, s := range map[string]*fakeSide{"account": {accErr: boom}, "host": {hostErr: boom}} {
		useSide(t, s)
		if _, err := New(Params{}).Plan(ctx); !errors.Is(err, boom) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h := &fakeNibfinHost{image: "old", failRB: boom}
	useSide(t, &fakeSide{host: h})
	if _, _, r, err := runHosted(t, Params{}); !errors.Is(err, boom) || r == nil {
		t.Errorf("read back: %v %v", err, r)
	}
	if err := New(Params{}).Apply(ctx, op.Plan{}); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("apply without plan: %v", err)
	}
	if _, err := New(Params{}).ReadBack(ctx, op.Plan{}); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("read back without plan: %v", err)
	}
}

// userREST answers GET user.
type userREST struct{}

func (userREST) DoWithContext(_ context.Context, _, _ string, _ io.Reader, resp any) error {
	return json.Unmarshal([]byte(`{"login":"Octo","id":42}`), resp)
}

func TestAccountOfGH(t *testing.T) {
	c, err := realSide{gh: userREST{}}.Account(context.Background())
	if err != nil || c != (caller{ID: 42, Login: "Octo"}) {
		t.Errorf("account %+v, %v", c, err)
	}
}

// An image that is gone after Apply is read back as not applied.
func TestUpgradeImageMissing(t *testing.T) {
	h := &fakeNibfinHost{image: "old"}
	useSide(t, &fakeSide{host: h})
	u := New(Params{})
	p, err := u.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Apply(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	h.present = false
	if _, err := u.ReadBack(context.Background(), p); op.Code(err) != op.CodeNotApplied {
		t.Errorf("read back: %v", err)
	}
}
