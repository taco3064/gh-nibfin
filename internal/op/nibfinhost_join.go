package op

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// This file is a station serving one more installation of the Nibfin App as
// its own user's (Proposal R5.29, R5.97): the host registers there, keeps the
// key and gets a connection in settings.json. init does it for a repository's
// installation, station add for each installation after the first.

// Item ids of a join; each is followed by ":<installation id>".
const (
	idJoinKey   = "host-key"
	idJoinEntry = "connection"
	// StationItem is the placeholder of init's items before the installation is
	// known.
	StationItem = "station"
)

// What a station is to an installation.
const (
	StationJoined  = "joined"
	StationServed  = "already served"
	StationNone    = "none on this machine"
	StationStopped = "machine stopped"
)

const connectsOnInit = "the station connects when gh nibfin init runs in a repository"

// preShared reports whether set names a default Worker gh nibfin no longer
// uses, or no installation for it: a station from before the shared Worker.
func preShared(set *runners.HostSettings) bool {
	return set.Worker != "" && (!runners.SameWorker(set.Worker, Nibfin.WorkerURL()) || set.Installation <= 0)
}

// staleSettings reports whether set was written before the shared Worker, so
// nibfin-host on a current image refuses it.
func staleSettings(set *runners.HostSettings) (bool, error) {
	conns, err := set.Connections()
	if err != nil {
		return false, err
	}
	for _, c := range conns {
		if c.Stale() {
			return true, nil
		}
	}
	return preShared(set), nil
}

// placement is where settings.json holds, or will hold, the connection to one
// installation.
type placement struct {
	installation int64
	// def is the default connection, whose key is host-key; otherwise conn
	// is a named one.
	def  bool
	conn runners.Connection
	// present is true when settings.json already has it.
	present bool
	// hosting is true when a hosting connection already serves the
	// installation for its admin.
	hosting bool
}

func (p placement) keyFile() string {
	if p.def {
		return "host-key"
	}
	return "host-keys/" + p.conn.ID
}

func ownConnectionID(installation int64) string {
	return "own-" + strconv.FormatInt(installation, 10)
}

func hostingConnectionID(installation int64) string {
	return "hosting-" + strconv.FormatInt(installation, 10)
}

// place finds the placement of the installation in set for the user.
func place(set *runners.HostSettings, user, installation int64) (placement, error) {
	url := Nibfin.WorkerURL()
	p := placement{installation: installation}
	if set.Worker != "" && runners.SameWorker(set.Worker, url) && set.Installation == installation {
		p.def, p.present = true, true
		return p, nil
	}
	conns, err := set.Connections()
	if err != nil {
		return p, err
	}
	for _, c := range conns {
		if c.Installation == installation && runners.SameWorker(c.Worker, url) {
			p.conn, p.present, p.hosting = c, true, !c.Own()
			return p, nil
		}
	}
	if set.Worker == "" {
		p.def = true
		return p, nil
	}
	p.conn = runners.Connection{ID: ownConnectionID(installation), Kind: runners.KindOwn, Worker: url, Installation: installation, User: user}
	return p, nil
}

// put adds the placement to set; one already there stays as it is. A default
// connection another run set meanwhile is not replaced.
func (p placement) put(set *runners.HostSettings) error {
	url := Nibfin.WorkerURL()
	if p.def {
		if set.Worker != "" && (set.Installation != p.installation || !runners.SameWorker(set.Worker, url)) {
			return Errorf(CodeInvalidArgument, "settings.json got another default connection since the plan; run the command again")
		}
		// An existing default for the same Worker keeps the URL it saved, so
		// a station saved with the former production URL is not rewritten.
		if set.Worker == "" {
			set.Worker, set.Installation = url, p.installation
		}
		return nil
	}
	conns, err := set.Connections()
	if err != nil {
		return err
	}
	for _, c := range conns {
		if c.ID == p.conn.ID && c.Installation == p.installation {
			return nil
		}
	}
	return set.AddConnection(p.conn)
}

// connectionKey reads the key of a named connection, "" when there is none.
func (n *nfHost) connectionKey(ctx context.Context, id string) (string, error) {
	out, _, err := hostScript(ctx, n.h, CodeStationInstallFailed, "read the host key of the connection "+id, nfConnectionKeyScript, nil, "", n.uid(), id)
	return strings.TrimSpace(out), err
}

// placedKey reads the placement's key, "" when there is none.
func (n *nfHost) placedKey(ctx context.Context, p placement) (string, error) {
	if !p.def {
		return n.connectionKey(ctx, p.conn.ID)
	}
	if in, _ := n.inst(); !in.Key {
		return "", nil
	}
	return n.readKey(ctx, CodeStationInstallFailed)
}

// keyAccepted reports whether the placement has a key and whether the Worker
// accepts it.
func (n *nfHost) keyAccepted(ctx context.Context, p placement) (has, ok bool, err error) {
	Checking(ctx, "host key")
	key, err := n.placedKey(ctx, p)
	if err != nil || key == "" {
		return false, false, err
	}
	ok, err = Nibfin.KeyValid(ctx, p.installation, key)
	return true, ok, err
}

// keyStep is the item that registers the host in the placement's installation.
func (n *nfHost) keyStep(ctx context.Context, id string, p placement, name string) (Step, error) {
	s := Step{ID: id, Action: "register host", Target: name, Detail: keyDetail(p.installation, n.dir(), p.keyFile()), Current: "absent", Next: "registered"}
	has, ok, err := n.keyAccepted(ctx, p)
	if err != nil {
		return s, err
	}
	switch {
	case ok:
		s.Current, s.NoChange = "registered", true
	case has:
		s.Current = "refused by the Worker; registered again"
	}
	return s, nil
}

// entryStep is the item that adds the placement to settings.json.
func entryStep(p placement) Step {
	what := "default connection"
	if !p.def {
		what = fmt.Sprintf("connection %s (%s)", p.conn.ID, p.conn.Kind)
	}
	s := Step{ID: idJoinEntry + ":" + strconv.FormatInt(p.installation, 10), Action: "add connection", Target: "settings.json",
		Detail: fmt.Sprintf("%s to installation %d; every other connection and setting is kept", what, p.installation), Current: presence(p.present), Next: "present", NoChange: p.present}
	return s
}

// register registers the host in the placement's installation and keeps the
// key in its file.
func (n *nfHost) register(ctx context.Context, io AuthIO, p placement, name string) error {
	key, err := Nibfin.RegisterHost(ctx, io, p.installation, name)
	if err != nil {
		return err
	}
	return n.write(ctx, CodeStationInstallFailed, p.keyFile(), []byte(key+"\n"), key)
}

// reload reads the host layout again and returns its settings.
func (n *nfHost) reload(ctx context.Context) (*runners.HostSettings, error) {
	next, err := loadHost(ctx, n.h, n.user)
	if err != nil {
		return nil, err
	}
	n.inv = next.inv
	set, err := n.settings()
	if err == nil && set == nil {
		err = Errorf(CodeNoStations, "%s/settings.json is gone; add a station first: gh nibfin station add claude", n.dir())
	}
	return set, err
}

// unitFor is the unit of the host with these settings: without any
// connection it is not started at boot.
func (n *nfHost) unitFor(image string, set *runners.HostSettings) (string, error) {
	unit, err := runners.Quadlet(runners.QuadletSpec{User: n.user, Image: image, Dir: n.dir(), Socket: n.inv.SocketPath(), NoBoot: !set.Connected()})
	if err != nil {
		return "", Errorf(CodeStationInstallFailed, "%v", err)
	}
	return unit, nil
}

// listed reports whether status.json shows the placement's connection.
func listed(st runners.HostStatus, p placement) bool {
	if p.def {
		return st.Worker.State != ""
	}
	_, ok := st.Connection(p.conn.ID)
	return ok
}

// StationJoin is the gh user's station on this machine serving one
// installation, which init plans, applies and reads back.
type StationJoin struct {
	user         int64
	installation int64
	io           AuthIO

	n     *nfHost
	place placement
	name  string
	unit  string
	state string
	notes []string
	steps []Step
}

// JoinStation is the join of the user's station to the installation; with
// installation 0, which is not known before the authorization, Plan only
// tells whether there is a station to join.
func JoinStation(user, installation int64, terminal *Terminal, interact Interactor) *StationJoin {
	return &StationJoin{user: user, installation: installation, io: AuthIO{Terminal: terminal, Interact: interact}, state: StationNone}
}

// State is what the station is to the installation once Plan ran: joined,
// already served, none on this machine or machine stopped.
func (j *StationJoin) State() string { return j.state }

// Notes say why nothing joins, or what the person has to do.
func (j *StationJoin) Notes() []string { return j.notes }

func (j *StationJoin) none(note string) ([]Step, error) {
	j.notes = []string{note}
	return nil, nil
}

// Plan plans the items; it only reads. It returns none when this machine has
// no station of the user.
func (j *StationJoin) Plan(ctx context.Context) ([]Step, error) {
	*j = StationJoin{user: j.user, installation: j.installation, io: j.io, state: StationNone}
	const noStation = "this machine has no station yet; add one with gh nibfin station add claude"
	if Nibfin == nil {
		return nil, errNoLookup()
	}
	h, err := detectHost(ctx)
	if err != nil {
		return j.none(noStation)
	}
	if h.NeedsStart() {
		j.state = StationStopped
		return j.none(h.Describe() + " is stopped; the next gh nibfin station add connects its station")
	}
	n, err := loadHost(ctx, h, j.user)
	if err != nil {
		return j.none("this machine's station could not be read: " + err.Error())
	}
	set, err := n.settings()
	if err != nil {
		return nil, err
	}
	// A customer's Claude login is shared by every station of the system
	// user, so none of them takes another installation (Proposal R5.100).
	// It comes first: station add is refused here to every gh user.
	if sharesCustomerLogin(n.inv) {
		return j.none(customerLoginTaken)
	}
	in, _ := n.inst()
	if set == nil || !in.HasUnit {
		return j.none(noStation)
	}
	stale, err := staleSettings(set)
	if err != nil {
		return nil, Errorf(CodeInvalidArgument, "%s/settings.json: %v; fix or delete it, then run the command again", n.dir(), err)
	}
	if stale {
		return j.none("this machine's station is registered with a Worker gh nibfin no longer uses; run gh nibfin station add claude")
	}
	j.n, j.name = n, set.Name
	if j.installation == 0 {
		j.state = StationJoined
		j.steps = []Step{{ID: StationItem, Action: "serve the installation", Target: n.service(), Detail: "checked after the authorization", Next: "served", AfterStart: true}}
		Checked(ctx, j.steps...)
		return j.steps, nil
	}
	if j.place, err = place(set, j.user, j.installation); err != nil {
		return nil, err
	}
	if j.place.hosting {
		j.state = StationServed
		return j.none("this machine's station already serves this installation for its admin (a hosting connection)")
	}
	suffix := ":" + strconv.FormatInt(j.installation, 10)
	key, err := n.keyStep(ctx, idJoinKey+suffix, j.place, j.name)
	if err != nil {
		return nil, err
	}
	entry := entryStep(j.place)
	steps := []Step{key, entry}

	next := set.Clone()
	if err := j.place.put(next); err != nil {
		return nil, err
	}
	if j.unit, err = n.unitFor(set.Image, next); err != nil {
		return nil, err
	}
	// Only a unit left out of the boot targets for want of a connection is
	// replaced here; upgrade changes any other difference.
	before, err := n.unitFor(set.Image, set)
	if err != nil {
		return nil, err
	}
	if before != j.unit && in.Unit == before {
		steps = append(steps, Step{ID: idUnit, Action: "update unit", Target: n.unitPath(), Detail: "starts nibfin-host at boot", Current: "not started at boot", Next: "current"})
	}

	svc := Step{ID: idService, Action: "restart", Target: n.service(), Detail: "once no job is running; running jobs keep running", Current: orUnknown(in.Active), Next: "active"}
	// A run that stopped before its restart left the connection unlisted.
	unlisted := false
	if st, ok := n.status(ctx); ok {
		unlisted = !listed(st, j.place)
	}
	svc.NoChange = key.NoChange && entry.NoChange && len(steps) == 2 && !unlisted
	if !in.Running() {
		svc.Action, svc.NoChange = "start", false
	}
	j.steps = append(steps, svc)
	j.state = StationServed
	if len(Changes(j.steps)) > 0 {
		j.state = StationJoined
	}
	Checked(ctx, j.steps...)
	return j.steps, nil
}

// Apply applies the changing items: the key, then the connection, then, once
// no job runs, the restart. nibfin-host does not start without the key of
// every connection.
func (j *StationJoin) Apply(ctx context.Context) error {
	for _, s := range Changes(j.steps) {
		var fn func() error
		switch {
		case strings.HasPrefix(s.ID, idJoinKey+":"):
			fn = func() error { return j.n.register(ctx, j.io, j.place, j.name) }
		case strings.HasPrefix(s.ID, idJoinEntry+":"):
			fn = func() error {
				set, err := j.n.reload(ctx)
				if err != nil {
					return err
				}
				next := set.Clone()
				if err := j.place.put(next); err != nil {
					return err
				}
				return j.n.write(ctx, CodeStationInstallFailed, "settings.json", next.Encode(), "")
			}
		case s.ID == idUnit:
			fn = func() error {
				_, err := j.n.script(ctx, CodeStationInstallFailed, "update "+j.n.unitPath(), nfUnitScript, strings.NewReader(j.unit), "")
				return err
			}
		case s.ID == idService:
			fn = func() error {
				if err := j.n.waitIdle(ctx, s, ""); err != nil {
					return err
				}
				return j.n.systemctl(ctx, CodeStationInstallFailed, s.Action)
			}
		default:
			continue
		}
		if err := Track(ctx, s, fn); err != nil {
			return err
		}
	}
	return nil
}

// ReadBack reads the items again: the key the Worker accepts, the connection,
// the unit and the service.
func (j *StationJoin) ReadBack(ctx context.Context, checks *Checks) error {
	if len(j.steps) == 0 {
		return nil
	}
	checks.Expect(j.steps...)
	set, err := j.n.reload(ctx)
	if err != nil {
		return err
	}
	p, err := place(set, j.user, j.installation)
	if err != nil {
		return err
	}
	_, accepted, err := j.n.keyAccepted(ctx, p)
	if err != nil {
		return err
	}
	in, _ := j.n.inst()
	ok := true
	for _, s := range j.steps {
		switch {
		case strings.HasPrefix(s.ID, idJoinKey+":"):
			checks.Set(s, accepted, map[bool]string{true: "registered", false: "not accepted by the Worker"}[accepted], "the Nibfin Worker does not accept this host's key")
			ok = ok && accepted
		case strings.HasPrefix(s.ID, idJoinEntry+":"):
			checks.Set(s, p.present, presence(p.present), "settings.json does not have the connection")
			ok = ok && p.present
		case s.ID == idUnit:
			current := in.HasUnit && in.Unit == j.unit
			checks.Set(s, current, map[bool]string{true: "current", false: "absent or different"}[current], "the quadlet unit is absent or different")
			ok = ok && current
		case s.ID == idService:
			state := orUnknown(in.Active)
			if st, read := j.n.status(ctx); read && !listed(st, p) {
				state += ", connection not reported yet"
			}
			checks.Set(s, in.Running(), state, j.n.service()+" is "+orUnknown(in.Active))
			ok = ok && in.Running()
		}
	}
	if !ok {
		return Errorf(CodeStationMissing, "the station does not serve installation %d", j.installation)
	}
	return nil
}

// keyDetailPrefix starts the detail of the item that registers the host in
// the installation.
func keyDetailPrefix(installation int64) string {
	return fmt.Sprintf("in installation %d with the Nibfin Worker %s", installation, Nibfin.WorkerURL())
}

// keyDetail is the detail of the item that registers the host in the
// installation; the one formatter keeps PlanServes in step with the items.
func keyDetail(installation int64, dir, keyFile string) string {
	return fmt.Sprintf("%s; the key is kept in %s/%s (mode 0600) only", keyDetailPrefix(installation), dir, keyFile)
}

// PlanServes reports whether station add's plan has the station serve the
// installation as its user's own: it has the item that registers the host
// there, new or already in place. A hosting connection has no such item.
func PlanServes(p Plan, installation int64) bool {
	prefix := keyDetailPrefix(installation) + ";"
	for _, s := range p.Steps {
		if (s.ID == idHostKey || strings.HasPrefix(s.ID, idHostKey+":")) && s.Action == "register host" && strings.HasPrefix(s.Detail, prefix) {
			return true
		}
	}
	return false
}
