package op

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// station remove, upgrade and the lookup of a station limited to named
// repositories, on a system user without a gh sign-in.

const (
	limitedDropID = idConnection + ":" + connID
	limitedKeyID  = idHostKey + ":" + connID
)

// readsSide counts what a command reads with a gh account.
type readsSide struct {
	*fakeSide
	reads int
}

func (s *readsSide) Caller(ctx context.Context) (Caller, error) {
	s.reads++
	return s.fakeSide.Caller(ctx)
}

func (s *readsSide) Installations(ctx context.Context, io AuthIO) ([]Installation, error) {
	s.reads++
	return s.fakeSide.Installations(ctx, io)
}

// limitedInstalled is a set up limited station and the gh reads from here on.
func limitedInstalled(t *testing.T) (*nfFake, *readsSide) {
	t.Helper()
	n, side := limitedFixture(t, true)
	if _, _, err := Run(context.Background(), addLimited(StationAddParams{Jobs: "2"}), &yes{}); err != nil {
		t.Fatal(err)
	}
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`+"\n")
	s := &readsSide{fakeSide: side}
	Nibfin = s
	return n, s
}

func busy(n *nfFake) {
	running := `{"jobs":[{"provider":"claude","state":"running"}]}`
	n.put(filepath.Join(n.stub, "status"), running)
	n.put(filepath.Join(n.stub, "feed"), running+"\n"+`{"jobs":[]}`+"\n")
}

func removed(t *testing.T, n *nfFake) {
	t.Helper()
	for _, f := range []string{n.unitFile(), hostFile(n, "host-keys/"+connID)} {
		if _, err := os.Stat(f); err == nil {
			t.Errorf("%s is left", f)
		}
	}
	if conns, err := n.settings(t).Connections(); err != nil || len(conns) != 0 {
		t.Errorf("connections %+v %v", conns, err)
	}
}

func TestRemoveLimitedStation(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(n *nfFake, s *readsSide)
		revoked int
	}{
		"idle":          {func(*nfFake, *readsSide) {}, 1},
		"a running job": {func(n *nfFake, _ *readsSide) { busy(n) }, 1},
		// The real Worker call counts a refused key as revoked.
		"revoked meanwhile": {func(_ *nfFake, s *readsSide) { s.valid = map[int64]string{} }, 1},
		"signed in as the station's user": {func(_ *nfFake, s *readsSide) {
			s.callerErr, s.caller = nil, Caller{Login: "Octo", ID: 42}
		}, 1},
		"signed in as another account": {func(_ *nfFake, s *readsSide) {
			s.callerErr, s.caller = nil, Caller{Login: "Other", ID: 7}
		}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			n, s := limitedInstalled(t)
			tc.prepare(n, s)
			var events []Event
			ctx := WithProgress(context.Background(), func(e Event) { events = append(events, e) })
			p, r, err := Run(ctx, claudeRemove(), &yes{})
			if err != nil {
				t.Fatalf("%v\n%+v", err, r)
			}
			confirmedAll(t, r)
			removed(t, n)
			if s.reads != 0 || len(s.revoked) != tc.revoked || len(p.Notes) != 0 {
				t.Errorf("gh reads %d, revoked %d, notes %v", s.reads, len(s.revoked), p.Notes)
			}
			if last := p.Steps[len(p.Steps)-1]; last.ID != limitedDropID {
				t.Errorf("last item %+v", last)
			}
			noSecret(t, "plan", p)
			noSecret(t, "result", r)
			noSecret(t, "events", events)
			noSecret(t, "arguments", n.args)
		})
	}
}

func TestRemoveLimitedStationUnreachableWorker(t *testing.T) {
	n, s := limitedInstalled(t)
	name := n.settings(t).Name
	s.revErr = Errorf(CodeWorkerError, "cannot reach the Worker with ck-1")
	var events []Event
	ctx := WithProgress(context.Background(), func(e Event) { events = append(events, e) })
	p, r, err := Run(ctx, claudeRemove(), &yes{})
	want := "gh nibfin station revoke 42:" + name + " (with --org for an organization)"
	if Code(err) != CodeWorkerError || !strings.HasPrefix(err.Error(), "the station is removed from this machine, but the Nibfin Worker could not be told: ") || !strings.Contains(err.Error(), want) {
		t.Fatalf("%v", err)
	}
	removed(t, n)
	for id, c := range items(t, r) {
		if c.Confirmed == (id == limitedKeyID) {
			t.Errorf("item %s confirmed %v: %s", id, c.Confirmed, c.Reason)
		}
	}
	failed := false
	for _, e := range events {
		failed = failed || e.ID == limitedKeyID && e.Phase == PhaseFailed
	}
	if !failed {
		t.Errorf("events %+v", events)
	}
	noSecret(t, "error", err.Error())
	noSecret(t, "plan", p)
	noSecret(t, "result", r)
	noSecret(t, "events", events)
	// Nothing is left, so the system user is one without a limited station.
	if _, err := claudeRemove().Plan(context.Background()); err == nil || !strings.Contains(err.Error(), "no gh sign-in") {
		t.Errorf("rerun: %v", err)
	}
}

// A removal that stopped is finished by the next run, without a sign-in.
func TestRemoveLimitedStationAfterAStop(t *testing.T) {
	noProvider := func(t *testing.T, n *nfFake) {
		set := n.settings(t)
		set.RemoveProvider("claude")
		n.put(hostFile(n, "settings.json"), string(set.Encode()))
	}
	keyless := func(t *testing.T, n *nfFake) {
		noProvider(t, n)
		os.Remove(hostFile(n, "host-keys/"+connID))
	}
	for name, tc := range map[string]struct {
		stop  func(t *testing.T, n *nfFake, s *readsSide)
		noted bool
	}{
		"after the provider":   {func(t *testing.T, n *nfFake, _ *readsSide) { noProvider(t, n) }, false},
		"after the revocation": {func(t *testing.T, n *nfFake, s *readsSide) { noProvider(t, n); s.valid = map[int64]string{} }, false},
		"after the key":        {func(t *testing.T, n *nfFake, _ *readsSide) { keyless(t, n) }, true},
		"after the unit and the volume": {func(t *testing.T, n *nfFake, _ *readsSide) {
			keyless(t, n)
			os.Remove(n.unitFile())
			os.Remove(filepath.Join(n.stub, "active", "nibfin-host-42.service"))
			n.fakeHost.volumes["claude"] = false
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			n, s := limitedInstalled(t)
			tc.stop(t, n, s)
			p, r, err := Run(context.Background(), StationRemove(StationRemoveParams{Provider: "claude", DeleteLogin: true}), &yes{})
			if err != nil {
				t.Fatalf("%v\n%+v", err, r)
			}
			confirmedAll(t, r)
			removed(t, n)
			if noted := strings.Contains(notesOf(r), "gh nibfin station list"); noted != tc.noted || s.reads != 0 {
				t.Errorf("notes %v %q, gh reads %d", p.Notes, notesOf(r), s.reads)
			}
		})
	}
}

func TestUpgradeLimitedStation(t *testing.T) {
	for name, prepare := range map[string]func(n *nfFake, s *readsSide){
		"idle":          func(*nfFake, *readsSide) {},
		"a running job": func(n *nfFake, _ *readsSide) { busy(n) },
		"revoked": func(_ *nfFake, s *readsSide) {
			s.valid = map[int64]string{}
		},
		"an unreachable Worker": func(_ *nfFake, s *readsSide) {
			s.validErr = Errorf(CodeWorkerError, "down")
			s.revErr = s.validErr
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			n, s := limitedInstalled(t)
			before := n.settings(t)
			prepare(n, s)
			lim := FindLimitedStation(ctx)
			if !lim.Found || lim.User != 42 || lim.Installation != 77 {
				t.Fatalf("lookup %+v", lim)
			}
			h, found, err := FindNibfinHost(ctx, lim.User)
			if err != nil || !found {
				t.Fatal(found, err)
			}
			steps, err := h.Plan(ctx, nfImage2)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := findID(steps, idRelay); ok {
				t.Errorf("planned a relay: %+v", steps)
			}
			if err := h.Apply(ctx, Changes(steps)); err != nil {
				t.Fatal(err)
			}
			var checks Checks
			if err := h.ReadBack(ctx, &checks, Result{}); err != nil {
				t.Fatal(err)
			}
			after := n.settings(t)
			conns, _ := after.Connections()
			if after.Image != nfImage2 || after.Count() != before.Count() || len(conns) != 1 || !conns[0].Limited || s.reads != 0 {
				t.Errorf("settings %s, gh reads %d", after.Encode(), s.reads)
			}
			if name == "a running job" && !strings.Contains(n.log(t, "podman.log"), "--follow") {
				t.Error("did not wait for the running job")
			}
		})
	}
}

// A station that cannot be read may have needed no sign-in, so a failed one
// says so.
func TestLimitedStationUnread(t *testing.T) {
	ctx := context.Background()
	n, s := limitedInstalled(t)
	s.callerErr = Errorf(CodeAuthUnavailable, "no gh sign-in")
	n.fakeHost.vm, n.fakeHost.stopped = true, true
	if FindLimitedStation(ctx).Found || n.fakeHost.starts != 0 {
		t.Fatal("found a station on a stopped machine, or started it")
	}
	_, err := claudeRemove().Plan(ctx)
	if Code(err) != CodeAuthUnavailable || !strings.HasPrefix(err.Error(), "no gh sign-in; the station on this machine could not be read: ") || !strings.Contains(err.Error(), "podman machine start") {
		t.Errorf("stopped: %v", err)
	}
	n.fakeHost.stopped = false
	n.env = append(n.env, "PATH=/nonexistent")
	if _, err := claudeRemove().Plan(ctx); Code(err) != CodeAuthUnavailable || !strings.Contains(err.Error(), "could not be read: ") {
		t.Errorf("failing: %v", err)
	}
}

func TestStationAddCommandWithACodeFromStdin(t *testing.T) {
	got := StationAddCommand(StationAddParams{Provider: "claude", Code: limitedCode, CodeFromStdin: true})
	if got != "gh nibfin station add claude --code -" {
		t.Errorf("command %q", got)
	}
}
