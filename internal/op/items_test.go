package op

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

// stepByID returns the plan item id.
func stepByID(t *testing.T, p Plan, id string) Step {
	t.Helper()
	for _, s := range p.Steps {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no item %q in %+v", id, p.Steps)
	return Step{}
}

// checkByID returns the read-back item id.
func checkByID(t *testing.T, r Result, id string) Check {
	t.Helper()
	items, _ := r[ResultItems].([]Check)
	for _, c := range items {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no item %q in %+v", id, items)
	return Check{}
}

func uniqueIDs(t *testing.T, p Plan) {
	t.Helper()
	seen := map[string]bool{}
	for _, s := range p.Steps {
		if s.ID == "" || seen[s.ID] {
			t.Errorf("item id %q empty or repeated in %+v", s.ID, p.Steps)
		}
		seen[s.ID] = true
	}
}

func TestLoginItems(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	useLoginHost(t, f)
	p, err := Login(LoginParams{}).Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	uniqueIDs(t, p)
	// claude is in place; codex needs its volume and a login.
	var noChange, change []string
	for _, s := range p.Steps {
		if s.NoChange {
			noChange = append(noChange, s.Action+" "+s.Target)
		} else {
			change = append(change, s.Action+" "+s.Target)
		}
	}
	if !reflect.DeepEqual(change, []string{"create volume nibfin-home-codex", "log in codex"}) || len(noChange) < 2 {
		t.Errorf("no change %q, change %q", noChange, change)
	}

	// Every item in place: a read-only plan whose items are confirmed.
	f = &fakeHost{volumes: map[string]bool{"claude": true, "codex": true}, loggedIn: map[string]bool{"claude": true, "codex": true}}
	useLoginHost(t, f)
	p, r, err := Run(context.Background(), Login(LoginParams{}), nil)
	if err != nil || !p.ReadOnly {
		t.Fatalf("plan %+v, err %v", p, err)
	}
	items, _ := r[ResultItems].([]Check)
	if len(items) == 0 {
		t.Fatalf("no items: %v", r)
	}
	for _, c := range items {
		if !c.Confirmed {
			t.Errorf("not confirmed: %+v", c)
		}
	}
}

func TestLoginProgress(t *testing.T) {
	f := &fakeHost{loginWorks: true, want: "the-code"}
	useLoginHost(t, f)
	in := &recInteract{code: "the-code"}
	// Each event records how many login steps were sent before it.
	var at []string
	ctx := WithProgress(context.Background(), func(e Event) {
		at = append(at, e.Phase+" "+e.ID+" @"+string(rune('0'+len(in.steps))))
	})
	if _, _, err := Run(ctx, Login(LoginParams{Provider: "claude", Interact: in}), nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"started volume:nibfin-home-claude @0", "done volume:nibfin-home-claude @0", "started login:claude @0", "done login:claude @3"}
	if !reflect.DeepEqual(at, want) {
		t.Errorf("events = %q", at)
	}
}

func TestLoginFailedItem(t *testing.T) {
	f := &fakeHost{want: "right", volumes: map[string]bool{"claude": true}}
	useLoginHost(t, f)
	ctx, rec := record(context.Background())
	_, _, err := Run(ctx, Login(LoginParams{Provider: "claude", Interact: &recInteract{code: "wrong"}}), nil)
	if Code(err) != CodeLoginFailed {
		t.Fatalf("err = %v", err)
	}
	if want := []string{"started login:claude", "failed login:claude"}; !reflect.DeepEqual(rec.lines(), want) {
		t.Errorf("events = %q", rec.lines())
	}
	if e, _ := rec.find(PhaseFailed, "login:claude"); e.Code != CodeLoginFailed || e.Message == "" {
		t.Errorf("failed = %+v", e)
	}
}

func TestLoginReadBackItems(t *testing.T) {
	// A named login that did not take: not confirmed, next to not_logged_in.
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": false}}
	useLoginHost(t, f)
	o := Login(LoginParams{Provider: "claude", Interact: &recInteract{}})
	p, err := o.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r, err := o.ReadBack(context.Background(), p)
	if Code(err) != CodeNotLoggedIn || r == nil {
		t.Fatalf("r %v, err %v", r, err)
	}
	if c := checkByID(t, r, "volume:nibfin-home-claude"); !c.Confirmed {
		t.Errorf("volume = %+v", c)
	}
	if c := checkByID(t, r, "login:claude"); c.Confirmed || c.Reason == "" {
		t.Errorf("login = %+v", c)
	}

	// The machine stopped: the host is not confirmed and the items not
	// read are reported with the error.
	f.stopped = true
	r, err = o.ReadBack(context.Background(), p)
	if Code(err) != CodePodmanFailed || r == nil {
		t.Fatalf("r %v, err %v", r, err)
	}
	if c := checkByID(t, r, "host"); c.Confirmed {
		t.Errorf("host = %+v", c)
	}
	if c := checkByID(t, r, "login:claude"); c.Confirmed || !strings.Contains(c.Reason, "not read back") {
		t.Errorf("login = %+v", c)
	}
}
