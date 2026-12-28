package op

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// hostConnect is the code part of station add --code (Proposal R5.97, R5.99, R5.102): a hosting
// operator registers the user's installed nibfin-host in the installation
// whose admin issued the one-time code and adds it to settings.json as a
// hosting connection, which takes verification jobs only. The default
// connection, the other connections and every other setting stay as they are.
type hostConnect struct {
	p StationAddParams

	// What Plan read and decided, which Apply and ReadBack use.
	host   runnerHost
	caller Caller
	n      *nfHost
	// installation and code are the parts of --code; limited is true when
	// the code names repositories.
	installation int64
	code         string
	limited      bool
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

// parsedCode is a registration code as gh nibfin station code shows it.
type parsedCode struct {
	installation int64
	// user is the GitHub user id of the admin who created a code that is
	// limited to repositories; 0 for a code without repositories.
	user int64
	code string
}

// limited reports whether the code names repositories.
func (c parsedCode) limited() bool { return c.user > 0 }

// parseCode splits <installation id>.<code>, or for a code that names
// repositories <installation id>.<user id>.<code>. The Worker's code has no
// dot, so the two forms cannot be confused. The error never repeats the value.
func parseCode(s string) (parsedCode, error) {
	bad := func() (parsedCode, error) {
		return parsedCode{}, Errorf(CodeInvalidArgument, "--code is not <installation id>.<code>, or <installation id>.<user id>.<code> for a code with named repositories, as gh nibfin station code shows it")
	}
	parts := strings.Split(s, ".")
	if len(parts) != 2 && len(parts) != 3 {
		return bad()
	}
	ids := make([]int64, len(parts)-1)
	for i, id := range parts[:len(parts)-1] {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 || strconv.FormatInt(n, 10) != id {
			return bad()
		}
		ids[i] = n
	}
	c := parsedCode{installation: ids[0], code: parts[len(parts)-1]}
	if len(ids) == 2 {
		c.user = ids[1]
	}
	if !codePattern.MatchString(c.code) {
		return bad()
	}
	return c, nil
}

// codePattern is a registration code the Worker may issue.
var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

func (c *hostConnect) keyStep() Step {
	return Step{ID: idConnectKey, Action: "register host", Target: c.name,
		Detail: fmt.Sprintf("in installation %d with the Nibfin Worker %s by the registration code; the key is kept only in %s (mode 0600)", c.installation, c.conn.Worker, c.keyPath()), Next: "registered"}
}

func (c *hostConnect) connectionStep() Step {
	return Step{ID: idConnection, Action: "add connection", Target: "settings.json connections",
		Detail: fmt.Sprintf("{id: %s, kind: %s, worker: %s, installation: %d, user: %d}; %s; every other connection and setting is kept", c.conn.ID, c.conn.Kind, c.conn.Worker, c.conn.Installation, c.conn.User, connectionRuns(c.conn)), Next: "present"}
}

// connectionRuns says which jobs a hosting connection takes.
func connectionRuns(c runners.Connection) string {
	if c.Limited {
		return "runs every job of the named repositories"
	}
	return "verification jobs only"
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
	c.unit = ""
	plan := Plan{Operation: "station add", Steps: []Step{}, Confirm: true}
	Checking(ctx, "host")
	h, err := detectHost(ctx)
	if err != nil {
		return plan, err
	}
	if h.NeedsStart() {
		return plan, errStopped(h, ", then run gh nibfin station add again")
	}
	c.host = h
	code, err := parseCode(c.p.Code)
	if err != nil {
		return plan, err
	}
	c.installation, c.code, c.limited = code.installation, code.code, code.limited()
	// A code with named repositories says whose station this is, so no gh
	// sign-in is read.
	if c.limited {
		c.caller = Caller{ID: code.user}
	} else {
		Checking(ctx, "gh account")
		if c.caller, err = Nibfin.Caller(ctx); err != nil {
			return plan, err
		}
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
		return plan, Errorf(CodeNoStations, "no nibfin-host%s for %s on %s; add a station first: gh nibfin station add claude", ofProfile(), c.caller.name(), h.Describe())
	}
	stale, err := staleSettings(set)
	if err != nil {
		return plan, Errorf(CodeInvalidArgument, "%s/settings.json: %v; fix or delete it, then run the command again", c.n.dir(), err)
	}
	if stale {
		return plan, Errorf(CodeInvalidArgument, "this station is registered with a Worker gh nibfin no longer uses; run gh nibfin station add claude first")
	}
	url := Nibfin.WorkerURL()
	c.name = set.Name
	conn, present := connectionTo(conns, url, c.installation)
	if set.Worker != "" && runners.SameWorker(set.Worker, url) && set.Installation == c.installation || present && conn.Own() {
		return plan, Errorf(CodeInvalidArgument, "this station already serves that installation as yours")
	}
	if !present {
		conn = runners.Connection{ID: hostingConnectionID(c.installation), Kind: runners.KindHosting, Worker: url, Installation: c.installation, User: c.caller.ID, Limited: c.limited}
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
	if v := c.p.VerificationJobs; v == nil || *v == 0 {
		plan.Notes = connectNotes(set, c.limited)
	}
	if c.limited && key.NoChange {
		plan.Notes = append(plan.Notes, codeUnused)
	}
	return plan, nil
}

// codeUnused says that a code with named repositories did nothing on a
// station that is registered already.
const codeUnused = "the station is already registered, so the code was not used and its repositories stay as registered; to change them, the admin revokes the station and gives a new code"

// connectNotes warn that a host without verification jobs gets no work from
// a hosting connection; on one with named repositories only the verification
// work waits. Such a station refuses station add without a code, so its remedy
// gives the code again, which a registered station does not spend. CODE stands
// in for the value, which is never repeated.
func connectNotes(set *runners.HostSettings, limited bool) []string {
	if n, has, ok := set.VerificationSlots(); !has || !ok || n != 0 {
		return nil
	}
	const none = "this host has 0 verification jobs, so "
	if limited {
		return []string{none + "the verification work of the named repositories waits; set them with gh nibfin station add claude --code CODE --verification-jobs N, where CODE is the code this station was set up with"}
	}
	return []string{none + "the connection gets no work; set them with gh nibfin station add claude --verification-jobs N"}
}

// Apply writes the key before settings.json names the connection, because
// nibfin-host does not start without the key of every connection.
func (c *hostConnect) Apply(ctx context.Context, plan Plan) error {
	if c.n == nil || c.conn.ID == "" {
		return Errorf(CodeInvalidArgument, "station add applies only a plan it made")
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
				return c.n.write(ctx, CodeStationInstallFailed, c.keyFile(), []byte(key+"\n"), key)
			}
		case idConnection:
			fn = func() error { return c.addConnection(ctx) }
		case idUnit:
			fn = func() error {
				_, err := c.n.script(ctx, CodeStationInstallFailed, "update "+c.n.unitPath(), nfUnitScript, strings.NewReader(c.unit), "")
				return err
			}
		case idService:
			fn = func() error { return c.n.systemctl(ctx, CodeStationInstallFailed, s.Action) }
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
		return Errorf(CodeNoStations, "%s/settings.json is gone; add a station first: gh nibfin station add claude", n.dir())
	}
	if x, ok := connectionTo(conns, c.conn.Worker, c.installation); ok && x.ID == c.conn.ID {
		return nil
	}
	next := set.Clone()
	if err := next.AddConnection(c.conn); err != nil {
		return Errorf(CodeInvalidArgument, "%s/settings.json: %v", n.dir(), err)
	}
	return n.write(ctx, CodeStationInstallFailed, "settings.json", next.Encode(), "")
}

// ReadBack checks the entry, the Worker's answer to the key and the service.
// The link state is information only: nibfin-host connects on its own.
func (c *hostConnect) ReadBack(ctx context.Context, plan Plan) (Result, error) {
	if c.n == nil || c.conn.ID == "" {
		return nil, Errorf(CodeInvalidArgument, "station add reads back only a plan it made")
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
		notes = append(notes, connectNotes(set, c.limited)...)
	}
	if k, ok := findID(plan.Steps, idConnectKey); ok && k.NoChange && c.limited {
		notes = append(notes, codeUnused)
	}
	checks.Fill(r, notes, nil)
	if !present || !accepted || !in.Running() {
		return r, Errorf(CodeStationMissing, "nibfin-host is not running with the connection %s registered with %s after station add", c.conn.ID, c.conn.Worker)
	}
	return r, nil
}
