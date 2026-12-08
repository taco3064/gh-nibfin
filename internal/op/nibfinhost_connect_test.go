package op

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	customerWorker = "https://nibfin-77.acme.workers.dev"
	otherWorker    = "https://nibfin-88.beta.workers.dev"
	regCode        = "nibfinreg_SECRETCODE"
	connID         = "nibfin-77"
	// hosted is a settings.json that already hosts another customer.
	hosted = `{"worker":"` + nfWorker + `","user":42,"name":"box","image":"` + nfImage + `","providers":{"claude":{"slots":2,"model":"opus"}},"limits":{"cpus":2},"verificationSlots":3,"connections":[{"id":"beta","worker":"` + otherWorker + `","user":88,"slotLimit":1}]}`
)

// fakeHosting is a customer's Worker that knows one registration code.
type fakeHosting struct {
	url      string
	names    []string
	codes    []string
	valid    map[string]bool
	checkErr error
}

func (w *fakeHosting) URL() string    { return w.url }
func (w *fakeHosting) OwnerID() int64 { return 77 }
func (w *fakeHosting) CheckInWithCode(_ context.Context, name, code string) (string, error) {
	w.names, w.codes = append(w.names, name), append(w.codes, code)
	if w.checkErr != nil {
		return "", w.checkErr
	}
	w.valid = map[string]bool{"ck-1": true}
	return "ck-1", nil
}
func (w *fakeHosting) KeyValid(_ context.Context, key string) (bool, error) { return w.valid[key], nil }

func connectFixture(t *testing.T) (*nfFake, *fakeSide) {
	t.Helper()
	n := newNFFake(t, &fakeHost{volumes: map[string]bool{}, loggedIn: map[string]bool{}})
	side := useSide(t, true)
	side.hosting = &fakeHosting{valid: map[string]bool{}}
	return n, side
}

func connect() Operation {
	return RunnerAdd(RunnerAddParams{Worker: customerWorker, Code: regCode, Count: DefaultRunnerAddCount})
}

func connectionKey(n *nfFake) string { return filepath.Join(n.hostDir(), "host-keys", connID) }

// writes are the instance files the scripts wrote, in order.
func writes(n *nfFake) []string {
	var out []string
	for _, a := range n.args {
		if len(a) == 2 && (a[1] == "settings.json" || a[1] == "host-keys/"+connID && len(out) == 0) {
			out = append(out, a[1])
		}
	}
	return out
}

func noSecret(t *testing.T, what string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{regCode, "ck-1"} {
		if strings.Contains(string(b), s) {
			t.Errorf("%s holds %s: %s", what, s, b)
		}
	}
}

func TestConnectRefusedInputs(t *testing.T) {
	two := 2
	for name, p := range map[string]RunnerAddParams{
		"no worker":          {Code: regCode},
		"a provider":         {Code: regCode, Worker: customerWorker, Provider: "claude"},
		"--org":              {Code: regCode, Worker: customerWorker, Org: "acme"},
		"verification slots": {Code: regCode, Worker: customerWorker, VerificationSlots: &two},
		"another count":      {Code: regCode, Worker: customerWorker, Count: 3},
		"no provider":        {Count: 2},
		"worker alone":       {Provider: "claude", Count: 2, Worker: customerWorker},
	} {
		_, err := RunnerAdd(p).Plan(context.Background())
		if Code(err) != CodeInvalidArgument || strings.Contains(err.Error(), regCode) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, count := range []int{0, DefaultRunnerAddCount} {
		if err := validateConnect(RunnerAddParams{Code: regCode, Worker: customerWorker, Count: count}); err != nil {
			t.Errorf("count %d: %v", count, err)
		}
	}
}

func TestConnectNeedsAnInstalledHost(t *testing.T) {
	ctx := context.Background()
	n, side := connectFixture(t)
	if _, err := connect().Plan(ctx); Code(err) != CodeNoRunners || !strings.Contains(err.Error(), "gh nibfin runner add <claude|codex>") {
		t.Errorf("no nibfin-host: %v", err)
	}
	// Settings without a unit, as runner remove leaves them.
	n.put(filepath.Join(n.hostDir(), "settings.json"), hosted)
	if _, err := connect().Plan(ctx); Code(err) != CodeNoRunners {
		t.Errorf("no unit: %v", err)
	}
	n.installed(t, hosted, nfImage)
	side.hostingErr = Errorf(CodeInvalidArgument, "not a Nibfin Worker URL")
	if _, err := connect().Plan(ctx); Code(err) != CodeInvalidArgument {
		t.Errorf("bad URL: %v", err)
	}
	side.hostingErr = nil
	if _, err := RunnerAdd(RunnerAddParams{Worker: nfWorker, Code: regCode}).Plan(ctx); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "own Nibfin Worker") {
		t.Errorf("default Worker: %v", err)
	}
	n.put(filepath.Join(n.hostDir(), "settings.json"), strings.Replace(hosted, `"id":"beta"`, `"id":"NIBFIN-77"`, 1))
	if _, err := connect().Plan(ctx); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "already has a connection") {
		t.Errorf("id collision: %v", err)
	}
	for _, bad := range []string{`{}`, `[{"id":"../x","worker":"` + otherWorker + `"}]`} {
		n.put(filepath.Join(n.hostDir(), "settings.json"), `{"worker":"`+nfWorker+`","user":42,"name":"box","connections":`+bad+`}`)
		if _, err := connect().Plan(ctx); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "settings.json") {
			t.Errorf("connections %s: %v", bad, err)
		}
	}
	if len(side.hosting.codes) != 0 || len(writes(n)) != 0 {
		t.Errorf("a refusal used the code or wrote: %v %v", side.hosting.codes, writes(n))
	}
	n.fakeHost.vm, n.fakeHost.stopped = true, true
	if _, err := connect().Plan(ctx); Code(err) != CodeMachineStopped {
		t.Errorf("stopped machine: %v", err)
	}
}

func TestConnectAddsOneConnectionAndReruns(t *testing.T) {
	ctx := context.Background()
	n, side := connectFixture(t)
	n.installed(t, hosted, nfImage)
	listed := `{"connections":[{"id":"` + connID + `","worker":{"state":"connected"}}]}`
	n.put(filepath.Join(n.stub, "status"), `{}`)

	var events []Event
	pctx := WithProgress(ctx, func(e Event) { events = append(events, e) })
	p, r, err := Run(pctx, connect(), &yes{})
	if err != nil {
		t.Fatalf("connect: %v\n%+v", err, r)
	}
	confirmedAll(t, r)
	noSecret(t, "plan", p)
	noSecret(t, "result", r)
	noSecret(t, "events", events)
	noSecret(t, "arguments", n.args)
	if got := writes(n); strings.Join(got, ",") != "host-keys/"+connID+",settings.json" {
		t.Errorf("writes %v", got)
	}
	if st, err := os.Stat(connectionKey(n)); err != nil || st.Mode().Perm() != 0o600 || n.read(t, connectionKey(n)) != "ck-1\n" {
		t.Errorf("connection key %v %v", st, err)
	}
	if n.read(t, filepath.Join(n.hostDir(), "host-key")) != "hk-1\n" {
		t.Error("the default key changed")
	}
	if strings.Join(side.hosting.names, ",") != "box" || side.hosting.codes[0] != regCode || len(side.queries) != 0 {
		t.Errorf("check-in %v, gh Worker queries %v", side.hosting.names, side.queries)
	}
	raw := n.read(t, filepath.Join(n.hostDir(), "settings.json"))
	for _, want := range []string{
		`"worker": "` + nfWorker + `"`, `"image": "` + nfImage + `"`, `"model":"opus"`, `"limits": {"cpus":2}`, `"verificationSlots": 3`,
		`"connections": [{"id":"beta","worker":"` + otherWorker + `","user":88,"slotLimit":1},{"id":"` + connID + `","worker":"` + customerWorker + `","user":77}]`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("settings.json lacks %s:\n%s", want, raw)
		}
	}
	if !strings.Contains(n.log(t, "systemctl.log"), "--user restart nibfin-host-42.service") {
		t.Error("no restart")
	}
	if r["link"] != "not reported" || r["connection"] != connID {
		t.Errorf("result %v", r)
	}

	// With the running host listing it, a rerun changes nothing.
	n.put(filepath.Join(n.stub, "status"), listed)
	p, r, err = Run(ctx, connect(), &yes{})
	if err != nil || len(p.Changes()) != 0 || len(side.hosting.codes) != 1 || r["link"] != "connected" {
		t.Errorf("rerun: %v %+v %v", err, p.Changes(), r)
	}

	// A crash after settings.json and before the restart leaves the running
	// host without the connection: only the restart is left.
	n.put(filepath.Join(n.stub, "status"), `{}`)
	p, err = connect().Plan(ctx)
	if got := p.Changes(); err != nil || len(got) != 1 || got[0].ID != idService || got[0].Action != "restart" {
		t.Errorf("before restart: %v %+v", err, got)
	}

	// A crash after the key and before settings.json: the key is kept and
	// the spent code is not used again.
	n.put(filepath.Join(n.hostDir(), "settings.json"), hosted)
	p, _, err = Run(ctx, connect(), &yes{})
	if k, _ := findID(p.Steps, idConnectKey); err != nil || !k.NoChange || len(side.hosting.codes) != 1 || !strings.Contains(n.read(t, filepath.Join(n.hostDir(), "settings.json")), connID) {
		t.Errorf("after the key: %v %+v", err, p.Steps)
	}

	// A revoked host registers again and keeps its entry.
	n.put(connectionKey(n), "old\n")
	n.put(filepath.Join(n.stub, "status"), listed)
	p, _, err = Run(ctx, connect(), &yes{})
	k, _ := findID(p.Steps, idConnectKey)
	e, _ := findID(p.Steps, idConnection)
	if err != nil || k.NoChange || !strings.Contains(k.Current, "refused") || !e.NoChange || len(side.hosting.codes) != 2 || n.read(t, connectionKey(n)) != "ck-1\n" {
		t.Errorf("revoked: %v %+v", err, p.Steps)
	}

	// A stopped service is started.
	os.Remove(filepath.Join(n.stub, "active", "nibfin-host-42.service"))
	p, err = connect().Plan(ctx)
	if s, _ := findID(p.Steps, idService); err != nil || s.Action != "start" || s.NoChange {
		t.Errorf("stopped service: %v %+v", err, p.Steps)
	}
}

func TestConnectFailures(t *testing.T) {
	ctx := context.Background()
	n, side := connectFixture(t)
	n.installed(t, strings.Replace(hosted, `"verificationSlots":3`, `"verificationSlots":0`, 1), nfImage)
	side.hosting.checkErr = Errorf(CodeWorkerError, "HOST_CODE_INVALID")
	p, _, err := Run(ctx, connect(), &yes{})
	if Code(err) != CodeWorkerError || len(writes(n)) != 0 {
		t.Errorf("refused code: %v, writes %v", err, writes(n))
	}
	if len(p.Notes) != 1 || !strings.Contains(p.Notes[0], "0 verification slots") {
		t.Errorf("notes %v", p.Notes)
	}
	if _, err := os.Stat(connectionKey(n)); err == nil {
		t.Error("a key was written")
	}
	// A service that does not start is not read back as done.
	side.hosting.checkErr = nil
	o := connect()
	p, err = o.Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(n.stub, "active", "nibfin-host-42.service"))
	if _, err := o.ReadBack(ctx, p); Code(err) != CodeRunnerMissing {
		t.Errorf("read back without applying: %v", err)
	}
	if err := (&hostConnect{}).Apply(ctx, p); Code(err) != CodeInvalidArgument {
		t.Errorf("apply without plan: %v", err)
	}
	if _, err := (&hostConnect{}).ReadBack(ctx, p); Code(err) != CodeInvalidArgument {
		t.Errorf("read back without plan: %v", err)
	}
}
