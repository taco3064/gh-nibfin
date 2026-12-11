package op

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// hostConnect is runner add --code (Proposal R5.97, R5.99, R5.102): a hosting
// operator registers the user's installed nibfin-host in the installation
// whose admin issued the one-time code and adds it to settings.json as a
// hosting connection, which takes verification jobs only. The default
// connection, the other connections and every other setting stay as they are.
type hostConnect struct {
	p RunnerAddParams

	// What Plan read and decided, which Apply and ReadBack use.
	host   runnerHost
	caller Caller
	n      *nfHost
	// installation and code are the parts of --code.
	installation int64
	code         string
	// conn is the connection to this installation: the stored one, or the
	// one to add. name is the name the host registers under.
	conn runners.Connection
	name string
	// unit is set when the station is to be started at boot from now on.
	unit string
}

// Item ids of the registration code form.
const (
	idConnectKey = "connection-key"
	idConnection = "connection"
)

// parseCode splits <installation id>.<registration code>, as gh nibfin host
// code shows it. The error never repeats the value.
func parseCode(s string) (int64, string, error) {
	id, code, ok := strings.Cut(s, ".")
	n, err := strconv.ParseInt(id, 10, 64)
	if !ok || err != nil || n <= 0 || strconv.FormatInt(n, 10) != id || !codePattern.MatchString(code) {
		return 0, "", Errorf(CodeInvalidArgument, "--code is not <installation id>.<code> as gh nibfin host code shows it")
	}
	return n, code, nil
}

// codePattern is a registration code the Worker may issue.
var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

// validateConnect refuses what the registration code form does not take,
// before anything is read. The default count is accepted, because the
// Dashboard's form always sends it.
func validateConnect(p RunnerAddParams) error {
	var what string
	switch {
	case p.Provider != "":
		what = "a provider"
	case p.VerificationSlots != nil:
		what = "--verification-slots"
	case p.Count != 0 && p.Count != DefaultRunnerAddCount:
		what = "--count"
	default:
		return nil
	}
	return Errorf(CodeInvalidArgument, "--code takes no %s: it only connects this host's nibfin-host to the installation; add Runners with a separate runner add", what)
}

func (c *hostConnect) keyStep() Step {
	return Step{ID: idConnectKey, Action: "register host", Target: c.name,
		Detail: fmt.Sprintf("in installation %d with the Nibfin Worker %s by the registration code; the key is kept only in %s (mode 0600)", c.installation, c.conn.Worker, c.keyPath()), Next: "registered"}
}

func (c *hostConnect) connectionStep() Step {
	return Step{ID: idConnection, Action: "add connection", Target: "settings.json connections",
		Detail: fmt.Sprintf("{id: %s, kind: %s, worker: %s, installation: %d, user: %d}; verification jobs only; every other connection and setting is kept", c.conn.ID, c.conn.Kind, c.conn.Worker, c.conn.Installation, c.conn.User), Next: "present"}
}

func (c *hostConnect) serviceStep() Step {
	return Step{ID: idService, Action: "restart", Target: c.n.service(), Detail: "reads the connections; running jobs keep running", Next: "active"}
}

func (c *hostConnect) keyFile() string { return "host-keys/" + c.conn.ID }

func (c *hostConnect) keyPath() string { return c.n.dir() + "/" + c.keyFile() }

// keyAccepted reports whether the connection has a key file and whether the
// Worker accepts its key.
func (c *hostConnect) keyAccepted(ctx context.Context) (has, ok bool, err error) {
	return c.n.keyAccepted(ctx, placement{installation: c.installation, conn: c.conn})
}

// settings is settings.json with its connections.
func (c *hostConnect) settings() (*runners.HostSettings, []runners.Connection, error) {
	set, err := c.n.settings()
	if err != nil || set == nil {
		return set, nil, err
	}
	conns, err := set.Connections()
	if err != nil {
		return nil, nil, Errorf(CodeInvalidArgument, "%s/settings.json: %v; fix or delete it, then run the command again", c.n.dir(), err)
	}
	return set, conns, nil
}

// connectionTo is the stored connection to the installation of the Worker.
func connectionTo(conns []runners.Connection, url string, installation int64) (runners.Connection, bool) {
	for _, x := range conns {
		if runners.SameWorker(x.Worker, url) && x.Installation == installation {
			return x, true
		}
	}
	return runners.Connection{}, false
}

// Plan only reads.
func (c *hostConnect) Plan(ctx context.Context) (Plan, error) {
	plan := Plan{Operation: "runner add", Steps: []Step{}, Confirm: true}
	Checking(ctx, "host")
	h, err := detectHost(ctx)
	if err != nil {
		return plan, err
	}
	if h.NeedsStart() {
		return plan, errStopped(h, ", then run gh nibfin runner add again")
	}
	c.host = h
	if c.installation, c.code, err = parseCode(c.p.Code); err != nil {
		return plan, err
	}
	Checking(ctx, "gh account")
	if c.caller, err = Nibfin.Caller(ctx); err != nil {
		return plan, err
	}
	if c.n, err = loadHost(ctx, h, c.caller.ID); err != nil {
		return plan, err
	}
	set, conns, err := c.settings()
	if err != nil {
		return plan, err
	}
	in, _ := c.n.inst()
	if !in.HasUnit || set == nil || set.Name == "" {
		return plan, Errorf(CodeNoRunners, "no nibfin-host%s for %s on %s; add this host first with gh nibfin runner add <claude|codex>", ofProfile(), c.caller.Login, h.Describe())
	}
	stale, err := staleSettings(set)
	if err != nil {
		return plan, Errorf(CodeInvalidArgument, "%s/settings.json: %v; fix or delete it, then run the command again", c.n.dir(), err)
	}
	if stale {
		return plan, Errorf(CodeInvalidArgument, "this station is registered with a Worker gh nibfin no longer uses; run gh nibfin runner add <claude|codex> first")
	}
	url := Nibfin.WorkerURL()
	c.name = set.Name
	conn, present := connectionTo(conns, url, c.installation)
	if set.Worker != "" && runners.SameWorker(set.Worker, url) && set.Installation == c.installation || present && conn.Own() {
		return plan, Errorf(CodeInvalidArgument, "this station already serves that installation as yours")
	}
	if !present {
		conn = runners.Connection{ID: hostingConnectionID(c.installation), Kind: runners.KindHosting, Worker: url, Installation: c.installation, User: c.caller.ID}
		for _, x := range conns {
			if strings.EqualFold(x.ID, conn.ID) {
				return plan, Errorf(CodeInvalidArgument, "%s/settings.json already has a connection %s, to %s; remove it before connecting", c.n.dir(), x.ID, x.Worker)
			}
		}
	}
	c.conn = conn

	// A key the Worker accepts is kept also without its entry, which an
	// interrupted run leaves: the code it used is spent.
	has, accepted, err := c.keyAccepted(ctx)
	if err != nil {
		return plan, err
	}
	key := c.keyStep()
	switch {
	case accepted:
		key.Current, key.NoChange = "registered", true
	case has:
		key.Current = "refused by the Worker; registered again"
	default:
		key.Current = "absent"
	}
	entry := c.connectionStep()
	entry.Current, entry.NoChange = presence(present), present

	svc := c.serviceStep()
	svc.Current = orUnknown(in.Active)
	listed := false
	if st, ok := c.n.status(ctx); ok {
		_, listed = st.Connection(conn.ID)
	}
	svc.NoChange = key.NoChange && entry.NoChange && listed
	if before, err := c.n.unitFor(set.Image, set); err != nil {
		return plan, err
	} else if !set.Connected() && in.Unit == before {
		// A station without any connection was left out of the boot
		// targets; its first connection puts it there.
		next := set.Clone()
		if err := next.AddConnection(c.conn); err != nil {
			return plan, Errorf(CodeInvalidArgument, "%s/settings.json: %v", c.n.dir(), err)
		}
		if c.unit, err = c.n.unitFor(set.Image, next); err != nil {
			return plan, err
		}
	}
	if !in.Running() {
		svc.Action, svc.NoChange = "start", false
	}
	plan.Steps = append(plan.Steps, key, entry)
	if c.unit != "" {
		plan.Steps = append(plan.Steps, Step{ID: idUnit, Action: "update unit", Target: c.n.unitPath(), Detail: "starts nibfin-host at boot", Current: "not started at boot", Next: "current"})
	}
	plan.Steps = append(plan.Steps, svc)
	Checked(ctx, plan.Steps...)
	plan.Notes = connectNotes(set)
	return plan, nil
}

// connectNotes warn that a host without verification slots gets no work from
// a hosting connection.
func connectNotes(set *runners.HostSettings) []string {
	if n, has, ok := set.VerificationSlots(); has && ok && n == 0 {
		return []string{"this host has 0 verification slots, so the connection gets no work; set them with gh nibfin runner add <claude|codex> --verification-slots N"}
	}
	return nil
}

// Apply writes the key before settings.json names the connection, because
// nibfin-host does not start without the key of every connection.
func (c *hostConnect) Apply(ctx context.Context, plan Plan) error {
	if c.n == nil || c.conn.ID == "" {
		return Errorf(CodeInvalidArgument, "runner add applies only a plan it made")
	}
	for _, s := range plan.Changes() {
		var fn func() error
		switch s.ID {
		case idConnectKey:
			fn = func() error {
				key, err := Nibfin.RegisterHostWithCode(ctx, c.installation, c.name, c.code)
				if err != nil {
					return err
				}
				return c.n.write(ctx, CodeRunnerInstallFailed, c.keyFile(), []byte(key+"\n"), key)
			}
		case idConnection:
			fn = func() error { return c.addConnection(ctx) }
		case idUnit:
			fn = func() error {
				_, err := c.n.script(ctx, CodeRunnerInstallFailed, "update "+c.n.unitPath(), nfUnitScript, strings.NewReader(c.unit), "")
				return err
			}
		case idService:
			fn = func() error { return c.n.systemctl(ctx, CodeRunnerInstallFailed, s.Action) }
		default:
			continue
		}
		if err := Track(ctx, s, fn); err != nil {
			return err
		}
	}
	return nil
}

// addConnection adds the entry to settings.json as it is now, so a change
// made since the plan is kept.
func (c *hostConnect) addConnection(ctx context.Context) error {
	n, err := loadHost(ctx, c.host, c.caller.ID)
	if err != nil {
		return err
	}
	c.n = n
	set, conns, err := c.settings()
	if err != nil {
		return err
	}
	if set == nil {
		return Errorf(CodeNoRunners, "%s/settings.json is gone; add this host first with gh nibfin runner add <claude|codex>", n.dir())
	}
	if x, ok := connectionTo(conns, c.conn.Worker, c.installation); ok && x.ID == c.conn.ID {
		return nil
	}
	next := set.Clone()
	if err := next.AddConnection(c.conn); err != nil {
		return Errorf(CodeInvalidArgument, "%s/settings.json: %v", n.dir(), err)
	}
	return n.write(ctx, CodeRunnerInstallFailed, "settings.json", next.Encode(), "")
}

// ReadBack checks the entry, the Worker's answer to the key and the service.
// The link state is information only: nibfin-host connects on its own.
func (c *hostConnect) ReadBack(ctx context.Context, plan Plan) (Result, error) {
	if c.n == nil || c.conn.ID == "" {
		return nil, Errorf(CodeInvalidArgument, "runner add reads back only a plan it made")
	}
	var checks Checks
	checks.Expect(plan.Steps...)
	r := Result{"host": c.host.Describe(), "worker": c.conn.Worker, "connection": c.conn.ID, "name": c.name}
	fail := func(err error) (Result, error) { return checks.Fill(r, nil, err), err }
	n, err := loadHost(ctx, c.host, c.caller.ID)
	if err != nil {
		return fail(err)
	}
	c.n = n
	set, conns, err := c.settings()
	if err != nil {
		return fail(err)
	}
	x, present := connectionTo(conns, c.conn.Worker, c.installation)
	present = present && x.ID == c.conn.ID
	checks.Set(c.connectionStep(), present, presence(present), "settings.json does not have the connection")
	_, accepted, err := c.keyAccepted(ctx)
	if err != nil {
		return fail(err)
	}
	checks.Set(c.keyStep(), accepted, map[bool]string{true: "registered", false: "not accepted by the Worker"}[accepted], "the Nibfin Worker does not accept this connection's key")
	in, _ := n.inst()
	if c.unit != "" {
		current := in.HasUnit && in.Unit == c.unit
		checks.Set(Step{ID: idUnit, Action: "update unit", Target: n.unitPath()}, current, map[bool]string{true: "current", false: "absent or different"}[current], "the quadlet unit is absent or different")
	}
	svc := c.serviceStep()
	if s, ok := findID(plan.Steps, idService); ok {
		svc = s
	}
	checks.Set(svc, in.Running(), orUnknown(in.Active), n.service()+" is "+orUnknown(in.Active))
	link := "not reported"
	if st, ok := n.status(ctx); ok {
		if s, ok := st.Connection(c.conn.ID); ok {
			link = s.Worker.State
		}
	}
	r["link"] = link
	notes := []string{"link of the connection " + c.conn.ID + ": " + link}
	if link == "not reported" {
		notes = append(notes, "a nibfin-host image that does not serve connections does not report the link; gh nibfin upgrade updates the image")
	}
	if set != nil {
		notes = append(notes, connectNotes(set)...)
	}
	checks.Fill(r, notes, nil)
	if !present || !accepted || !in.Running() {
		return r, Errorf(CodeRunnerMissing, "nibfin-host is not running with the connection %s registered with %s after runner add", c.conn.ID, c.conn.Worker)
	}
	return r, nil
}
