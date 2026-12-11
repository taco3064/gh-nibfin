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
	hostingInst = int64(77)
	regCode     = "nibfinreg_SECRETCODE"
	fullCode    = "77." + regCode
	connID      = "hosting-77"
	otherConn   = `{"id":"own-88","kind":"own","worker":"` + nfWorker + `","installation":88,"user":42,"slotLimit":1}`
	// hosted is a settings.json that serves a second installation already.
	hosted = `{"worker":"` + nfWorker + `","installation":10,"user":42,"name":"box","image":"` + nfImage + `","providers":{"claude":{"slots":2,"model":"opus"}},"limits":{"cpus":2},"verificationSlots":3,"connections":[` + otherConn + `]}`
)

func connectFixture(t *testing.T) (*nfFake, *fakeSide) {
	t.Helper()
	n := newNFFake(t, &fakeHost{volumes: map[string]bool{}, loggedIn: map[string]bool{}})
	return n, useSide(t)
}

func connect() Operation {
	return RunnerAdd(RunnerAddParams{Code: fullCode, Count: DefaultRunnerAddCount})
}

func connectionKey(n *nfFake) string { return filepath.Join(n.hostDir(), "host-keys", connID) }

// writes are the instance files the scripts wrote, in order.
func writes(n *nfFake) []string {
	var out []string
	for _, a := range n.args {
		if len(a) == 2 && (a[1] == "settings.json" || a[1] == "host-keys/"+connID) {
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
	connectFixture(t)
	two := 2
	for name, p := range map[string]RunnerAddParams{
		"a provider":         {Code: fullCode, Provider: "claude"},
		"verification slots": {Code: fullCode, VerificationSlots: &two},
		"another count":      {Code: fullCode, Count: 3},
		"no provider":        {Count: 2},
		"no installation":    {Code: regCode},
		"no code":            {Code: "77."},
		"installation 0":     {Code: "0." + regCode},
		"a padded id":        {Code: "077." + regCode},
		"a bad character":    {Code: fullCode + " x"},
	} {
		_, err := RunnerAdd(p).Plan(context.Background())
		if Code(err) != CodeInvalidArgument && Code(err) != CodeNoRunners || strings.Contains(err.Error(), regCode) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, count := range []int{0, DefaultRunnerAddCount} {
		if err := validateConnect(RunnerAddParams{Code: fullCode, Count: count}); err != nil {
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
	for _, own := range []string{"10.", "88."} {
		if _, err := RunnerAdd(RunnerAddParams{Code: own + regCode}).Plan(ctx); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "as yours") {
			t.Errorf("own installation %s %v", own, err)
		}
	}
	n.put(filepath.Join(n.hostDir(), "settings.json"), strings.Replace(hosted, `"id":"own-88"`, `"id":"HOSTING-77"`, 1))
	if _, err := connect().Plan(ctx); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "already has a connection") {
		t.Errorf("id collision: %v", err)
	}
	n.put(filepath.Join(n.hostDir(), "settings.json"), strings.Replace(hosted, `"installation":10,`, "", 1))
	if _, err := connect().Plan(ctx); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "no longer uses") {
		t.Errorf("stale station: %v", err)
	}
	for _, bad := range []string{`{}`, `[{"id":"../x","worker":"` + nfWorker + `"}]`} {
		n.put(filepath.Join(n.hostDir(), "settings.json"), `{"worker":"`+nfWorker+`","installation":10,"user":42,"name":"box","connections":`+bad+`}`)
		if _, err := connect().Plan(ctx); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "settings.json") {
			t.Errorf("connections %s: %v", bad, err)
		}
	}
	if len(side.codes) != 0 || len(writes(n)) != 0 {
		t.Errorf("a refusal used the code or wrote: %v %v", side.codes, writes(n))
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
	if strings.Join(side.names, ",") != "box" || side.codes[0] != regCode || side.registered[0] != hostingInst {
		t.Errorf("registration %v in %v", side.names, side.registered)
	}
	raw := n.read(t, filepath.Join(n.hostDir(), "settings.json"))
	for _, want := range []string{
		`"worker": "` + nfWorker + `"`, `"installation": 10`, `"image": "` + nfImage + `"`, `"model":"opus"`, `"limits": {"cpus":2}`, `"verificationSlots": 3`,
		`"connections": [` + otherConn + `,{"id":"` + connID + `","kind":"hosting","worker":"` + nfWorker + `","installation":77,"user":42}]`,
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
	if err != nil || len(p.Changes()) != 0 || len(side.codes) != 1 || r["link"] != "connected" {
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
	if k, _ := findID(p.Steps, idConnectKey); err != nil || !k.NoChange || len(side.codes) != 1 || !strings.Contains(n.read(t, filepath.Join(n.hostDir(), "settings.json")), connID) {
		t.Errorf("after the key: %v %+v", err, p.Steps)
	}

	// A revoked host registers again and keeps its entry.
	n.put(connectionKey(n), "old\n")
	n.put(filepath.Join(n.stub, "status"), listed)
	p, _, err = Run(ctx, connect(), &yes{})
	k, _ := findID(p.Steps, idConnectKey)
	e, _ := findID(p.Steps, idConnection)
	if err != nil || k.NoChange || !strings.Contains(k.Current, "refused") || !e.NoChange || len(side.codes) != 2 || n.read(t, connectionKey(n)) != "ck-1\n" {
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
	side.regErr = Errorf(CodeWorkerError, "HOST_CODE_INVALID")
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
	side.regErr = nil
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
