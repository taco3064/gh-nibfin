package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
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
	// removed is a nibfin-host runner remove took to 0 slots.
	removed bool
}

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
}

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
	oldSide, oldLatest := newSide, latestImage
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
	useSide(t, &fakeSide{host: h})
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
	for _, want := range []string{"-R o/r is not used", "does not check the permissions"} {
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

// Without an installed nibfin-host upgrade stops before any write, since it
// deploys no Worker.
func TestUpgradeWithoutAHost(t *testing.T) {
	for name, h := range map[string]*fakeNibfinHost{"none": nil, "0 slots": {removed: true}} {
		useSide(t, &fakeSide{host: h})
		_, err := New(Params{}).Plan(context.Background())
		if op.Code(err) != op.CodeWorkerMissing || !strings.Contains(err.Error(), "upgrade without a nibfin-host on this machine") {
			t.Errorf("%s: %v", name, err)
		}
		if h != nil && (h.pulls != 0 || len(h.applied) != 0) {
			t.Errorf("%s: wrote %+v", name, h)
		}
	}
}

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
