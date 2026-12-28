package op

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	limitedCode = "77.42." + regCode
	loginCmd    = "gh nibfin login claude"
)

// limitedFixture is a machine without a gh sign-in: reading the gh user or the
// installations fails.
func limitedFixture(t *testing.T, loggedIn bool) (*nfFake, *fakeSide) {
	t.Helper()
	n := newNFFake(t, &fakeHost{volumes: map[string]bool{"claude": loggedIn}, loggedIn: map[string]bool{"claude": loggedIn}, loginWorks: true, want: "the-code"})
	side := useSide(t)
	side.callerErr, side.instErr = errors.New("no gh sign-in"), errors.New("no authorization")
	side.valid = map[int64]string{}
	return n, side
}

func addLimited(p StationAddParams) Operation {
	p.Provider, p.Code = "claude", limitedCode
	return StationAdd(p)
}

func hostFile(n *nfFake, name string) string { return filepath.Join(n.hostDir(), name) }

func notesOf(r Result) string { s, _ := r[ResultNotes].([]string); return strings.Join(s, "\n") }

func TestAddLimitedStation(t *testing.T) {
	ctx := context.Background()
	n, side := limitedFixture(t, true)
	var events []Event
	pctx := WithProgress(ctx, func(e Event) { events = append(events, e) })
	p, r, err := Run(pctx, addLimited(StationAddParams{Jobs: "2"}), &yes{})
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	confirmedAll(t, r)
	noSecret(t, "plan", p)
	noSecret(t, "result", r)
	noSecret(t, "events", events)
	noSecret(t, "arguments", n.args)
	for _, id := range []string{idAuth, idHostKey, idRelay} {
		if s, ok := findID(p.Steps, id); ok {
			t.Errorf("planned %+v", s)
		}
	}
	set := n.settings(t)
	conns, err := set.Connections()
	if err != nil || len(conns) != 1 || !conns[0].Limited || conns[0].Kind != "hosting" || conns[0].User != 42 || set.User != 42 || set.Worker != "" || set.Count() != 2 {
		t.Errorf("settings %+v %+v %v", set, conns, err)
	}
	if len(side.names) != 1 || !strings.HasPrefix(side.names[0], "my-host-01-") || !strings.HasSuffix(side.names[0], "-u1000") || side.codes[0] != regCode {
		t.Errorf("registered %v", side.names)
	}
	if !strings.Contains(n.read(t, n.unitFile()), "WantedBy=default.target") {
		t.Errorf("unit %s", n.read(t, n.unitFile()))
	}
	if !strings.Contains(notesOf(r), "already logged in") || strings.Contains(notesOf(r), "code was not used") {
		t.Errorf("notes %v", r[ResultNotes])
	}

	// A second run changes nothing and does not use the code.
	p, r, err = Run(ctx, addLimited(StationAddParams{}), &yes{})
	if err != nil || len(side.codes) != 1 || !strings.Contains(notesOf(r), "code was not used") || strings.Contains(notesOf(r), "already logged in") {
		t.Errorf("second run: %v %v %v", err, r[ResultNotes], p.Changes())
	}

	// A run interrupted between the key and the connection adds only the
	// connection.
	conn := `"connections": [`
	raw := n.read(t, hostFile(n, "settings.json"))
	i := strings.Index(raw, conn)
	j := i + strings.Index(raw[i:], "]")
	n.put(hostFile(n, "settings.json"), raw[:i+len(conn)]+raw[j:])
	p, r, err = Run(ctx, addLimited(StationAddParams{}), &yes{})
	if err != nil || len(side.codes) != 1 {
		t.Fatalf("after the key: %v %+v", err, p.Steps)
	}
	if conns, _ := n.settings(t).Connections(); len(conns) != 1 || !conns[0].Limited {
		t.Errorf("connections %+v", conns)
	}
}

func TestAddLimitedStationNoPrompt(t *testing.T) {
	ctx := context.Background()
	n, side := limitedFixture(t, false)
	zero := 0
	p, r, err := Run(ctx, addLimited(StationAddParams{NoPrompt: true, VerificationJobs: &zero}), &yes{})
	if Code(err) != CodeLoginNeeded || CommandOf(err) != loginCmd || strings.Contains(err.Error(), regCode) {
		t.Fatalf("%v (command %q)", err, CommandOf(err))
	}
	noSecret(t, "plan", p)
	noSecret(t, "result", r)
	if s, _ := findID(p.Steps, "login:claude"); s.Blocked == nil {
		t.Errorf("login item %+v", s)
	}
	for _, c := range r[ResultItems].([]Check) {
		if c.Confirmed == (c.ID == "login:claude") {
			t.Errorf("item %s confirmed %v: %s", c.ID, c.Confirmed, c.Reason)
		}
	}
	if len(side.codes) != 1 || n.read(t, hostFile(n, "host-keys/"+connID)) == "" || !strings.Contains(n.read(t, hostFile(n, "settings.json")), `"limited":true`) {
		t.Error("the station is not set up and connected")
	}
	// The remedy is one this station accepts: station add with the code.
	const remedy = "gh nibfin station add claude --code CODE --verification-jobs N"
	waits := func(notes string) {
		t.Helper()
		if !strings.Contains(notes, "verification work of the named repositories waits") || !strings.Contains(notes, remedy) {
			t.Errorf("notes %q", notes)
		}
	}
	waits(notesOf(r))

	// login claude on that station needs no gh sign-in, and without a
	// terminal shows the address and takes the code.
	in := &recInteract{code: "the-code"}
	if _, _, err := Run(ctx, Login(LoginParams{Provider: "claude", Interact: in}), nil); err != nil {
		t.Fatalf("login: %v %v", err, in.steps)
	}
	if got := strings.Join(kinds(in.steps), ","); got != StepOpenURL+","+StepCodeRequested+","+StepSucceeded {
		t.Errorf("login steps %s", got)
	}

	// A second run plans with the same note.
	again, err := addLimited(StationAddParams{}).Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	waits(strings.Join(again.Notes, " "))

	two := 2
	if _, _, err := Run(ctx, addLimited(StationAddParams{VerificationJobs: &two}), &yes{}); err != nil {
		t.Fatalf("the remedy: %v", err)
	}
	if v, _, _ := n.settings(t).VerificationSlots(); v != 2 || len(side.codes) != 1 {
		t.Errorf("verification jobs %d, codes %d", v, len(side.codes))
	}
}

func TestAddLimitedStationLogsInFirst(t *testing.T) {
	n, _ := limitedFixture(t, false)
	in := &recInteract{code: "the-code"}
	_, r, err := Run(context.Background(), addLimited(StationAddParams{Interact: in}), &yes{})
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	confirmedAll(t, r)
	if len(in.steps) == 0 || !strings.Contains(n.read(t, hostFile(n, "settings.json")), `"limited":true`) {
		t.Errorf("steps %v", in.steps)
	}
}

// Two customers of one machine, each under its own system user, get different
// station names.
func TestAddLimitedStationNames(t *testing.T) {
	var names []string
	for _, uid := range []string{"1000", "1001"} {
		t.Run(uid, func(t *testing.T) {
			n, side := limitedFixture(t, true)
			// No memory controller, so no resource slice is read back.
			n.fakeHost.probe = strings.NewReplacer("uid 1000", "uid "+uid, "cpuset cpu io memory pids", "pids").Replace(defaultProbe)
			if _, _, err := Run(context.Background(), addLimited(StationAddParams{}), &yes{}); err != nil {
				t.Fatal(err)
			}
			names = append(names, side.names...)
		})
	}
	if len(names) != 2 || names[0] == names[1] {
		t.Errorf("names %v", names)
	}
}

func TestLimitedCodeNeedsASystemUserOfItsOwn(t *testing.T) {
	ctx := context.Background()
	other := func(n *nfFake) string { return filepath.Join(filepath.Dir(n.hostDir()), "43", "settings.json") }
	for name, prepare := range map[string]func(t *testing.T, n *nfFake){
		"an own connection":    func(t *testing.T, n *nfFake) { n.installed(t, station, nfImage) },
		"a hosting connection": func(t *testing.T, n *nfFake) { n.put(hostFile(n, "settings.json"), hosted) },
		"another station with jobs": func(t *testing.T, n *nfFake) {
			n.put(other(n), strings.Replace(station, `"user":42`, `"user":43`, 1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			n, side := limitedFixture(t, true)
			prepare(t, n)
			before := n.read(t, hostFile(n, "settings.json"))
			_, err := addLimited(StationAddParams{}).Plan(ctx)
			if Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "another system user") {
				t.Fatalf("%v", err)
			}
			if len(side.codes) != 0 || n.read(t, hostFile(n, "settings.json")) != before {
				t.Error("the refusal used the code or wrote")
			}
		})
	}
}

// A system user with a limited station takes no other station add and no
// further installation.
func TestLimitedStationStaysAlone(t *testing.T) {
	ctx := context.Background()
	n, side := limitedFixture(t, true)
	if _, _, err := Run(ctx, addLimited(StationAddParams{}), &yes{}); err != nil {
		t.Fatal(err)
	}
	before := n.read(t, hostFile(n, "settings.json"))
	side.callerErr, side.instErr = nil, nil
	for name, p := range map[string]StationAddParams{
		"without a code":   {Provider: "claude"},
		"with a plain one": {Provider: "claude", Code: "88." + regCode},
	} {
		_, err := StationAdd(p).Plan(ctx)
		if Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "another system user") || strings.Contains(err.Error(), regCode) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, installation := range []int64{0, 99} {
		j := JoinStation(42, installation, nil, nil)
		steps, err := j.Plan(ctx)
		if err != nil || len(steps) != 0 || j.State() != StationNone || !strings.Contains(strings.Join(j.Notes(), " "), "one customer's login") {
			t.Errorf("init %d: %v %v %v", installation, err, steps, j.Notes())
		}
	}
	// A gh user without a station here is not told to add one.
	j := JoinStation(7, 99, nil, nil)
	if _, err := j.Plan(ctx); err != nil || !strings.Contains(strings.Join(j.Notes(), " "), "one customer's login") || strings.Contains(strings.Join(j.Notes(), " "), "station add") {
		t.Errorf("init of another user: %v %v", err, j.Notes())
	}
	if n.read(t, hostFile(n, "settings.json")) != before {
		t.Error("settings.json changed")
	}

	// A second station of the system user with a unit ends the limited one's
	// use without a gh sign-in.
	side.callerErr = errors.New("no gh sign-in")
	os.MkdirAll(filepath.Join(filepath.Dir(n.hostDir()), "43"), 0o755)
	n.put(filepath.Join(filepath.Dir(n.hostDir()), "43", "settings.json"), `{"user":43,"providers":{"claude":{}},"slots":1}`)
	if _, err := Login(LoginParams{Provider: "claude"}).Plan(ctx); err == nil || !strings.Contains(err.Error(), "no gh sign-in") {
		t.Errorf("login: %v", err)
	}
}

// On a stopped podman machine the login is known only after the start, and a
// run told never to prompt still sets the station up.
func TestAddLimitedStationNoPromptAfterStart(t *testing.T) {
	n, side := limitedFixture(t, false)
	n.fakeHost.vm, n.fakeHost.stopped = true, true
	_, r, err := Run(context.Background(), addLimited(StationAddParams{NoPrompt: true}), &yes{})
	if Code(err) != CodeLoginNeeded || CommandOf(err) != loginCmd {
		t.Fatalf("%v\n%+v", err, r)
	}
	if len(side.codes) != 1 || !strings.Contains(n.read(t, hostFile(n, "settings.json")), `"limited":true`) {
		t.Error("the station is not set up and connected")
	}
}
