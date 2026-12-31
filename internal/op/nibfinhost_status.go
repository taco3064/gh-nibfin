package op

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/taco3064/gh-nibfin/internal/repair"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// This file is status's read of the gh user's nibfin-host on this host
// (Proposal R5.43, R5.90, R9.5, R9.23): whether this host has one, its
// settings, service, Worker link, slots and jobs from status.json, the host
// key for the Worker read, a job's log and the push feed of status.json. It
// only reads: a stopped machine is reported, never started.

// The states of a nibfin-host read. Absent is told apart from unknown, so a
// host that could not be read is never reported as one without nibfin-host.
const (
	// HostPresent is a host that was read and has nibfin-host settings for
	// the gh user.
	HostPresent = "present"
	// HostAbsent is a host that was read and has none for the gh user.
	HostAbsent = "absent"
	// HostUnknown is a host that could not be read: Podman missing or
	// failing, a stopped podman machine or a failed nibfin-host read.
	HostUnknown = "unknown"
)

const (
	// nfLogScript prints one job's log through nibfin-host's own CLI in its
	// container; $2 is the job id, a UUID checked before the call.
	nfLogScript = `exec podman exec "nibfin-host-$1" nibfin host log "$2"
`
)

// NibfinHostReport is the gh user's nibfin-host on this host as status
// reports it.
type NibfinHostReport struct {
	// Installed is whether this host has nibfin-host settings for the gh
	// user; nil when the host could not be read.
	Installed *bool `json:"installed"`
	// Service is the systemd user service's is-active.
	Service string `json:"service,omitempty"`
	// Image is the image the settings run; Worker the Worker URL they name;
	// Name the host name the Worker knows.
	Image  string `json:"image,omitempty"`
	Worker string `json:"worker,omitempty"`
	Name   string `json:"name,omitempty"`
	// Link is nibfin-host's connection to the Worker, from status.json;
	// absent while the service is not running.
	Link *HostLink `json:"link,omitempty"`
	// Shared is the station's concurrent jobs, which its providers share:
	// the total from the settings, busy from status.json. JobsAuto is true
	// when the total follows the resource budget.
	Shared   *HostSlotCount `json:"shared,omitempty"`
	JobsAuto bool           `json:"jobsAuto,omitempty"`
	// Slots are each provider's entry in the older form: the station's total
	// and the provider's busy count.
	Slots []HostSlot `json:"slots"`
	// Verification are the verification slots the running nibfin-host
	// reports in status.json, apart from Runners; absent when it reports
	// none.
	Verification *HostSlotCount `json:"verification,omitempty"`
	// Jobs are the running and held jobs of status.json whose fields are
	// valid.
	Jobs []HostJobReport `json:"jobs"`
	// WaitingJobs are the valid jobs of status.json that the station holds
	// but has not started, for want of a free place; absent when there is
	// none. StartedAt is when each arrived.
	WaitingJobs []HostJobReport `json:"waitingJobs,omitempty"`
	Error       *Error          `json:"error,omitempty"`

	// linkID is the connection whose link is the station's, "" for the
	// default one.
	linkID string
}

// HostLink is nibfin-host's connection to its Worker.
type HostLink struct {
	// State is connecting, connected or key-refused.
	State string `json:"state"`
	Since string `json:"since,omitempty"`
}

// HostSlot is one provider's slots on this host.
type HostSlot struct {
	Provider string `json:"provider"`
	Total    int    `json:"total"`
	Busy     int    `json:"busy"`
}

// HostSlotCount is a number of concurrent jobs or of verification jobs and
// how many of them are busy.
type HostSlotCount struct {
	Total int `json:"total"`
	Busy  int `json:"busy"`
}

// HostJobReport is one job of nibfin-host: running, held or waiting for a
// free place.
type HostJobReport struct {
	// ID is the job id, which names its log.
	ID string `json:"id"`
	// Repo is OWNER/REPO.
	Repo  string `json:"repo"`
	Issue int    `json:"issue,omitempty"`
	SHA   string `json:"sha,omitempty"`
	Stage string `json:"stage"`
	// Provider is the provider whose slot the job uses; light stages use
	// none.
	Provider string `json:"provider,omitempty"`
	// State is running, held or waiting; a held job carries its Code.
	State     string `json:"state"`
	Code      string `json:"code,omitempty"`
	StartedAt string `json:"startedAt"`
	// Reason is why a held job is held, on one line: the cause and the next
	// step. Absent when nibfin-host recorded none.
	Reason string `json:"reason,omitempty"`
}

// The values a job field must have before it is reported or forms a link
// or a script argument.
var (
	jobSHAPattern  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	jobCodePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
	// A job's stage is checked by its form, not against a list of known
	// names, so a stage the Nibfin Worker adds later is shown by its name.
	jobStagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// repoPattern is OWNER/REPO as GitHub allows the names; ValidRepo also
// refuses a name of dots only.
var repoPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}$`)

// ValidRepo reports whether s is OWNER/REPO that may form a link or a
// request path.
func ValidRepo(s string) bool {
	_, name, _ := strings.Cut(s, "/")
	return repoPattern.MatchString(s) && strings.Trim(name, ".") != ""
}

// ValidJobStage reports whether s is a job stage that may be shown.
func ValidJobStage(s string) bool { return jobStagePattern.MatchString(s) }

// ValidJobID reports whether id is a job id: a UUID.
func ValidJobID(id string) bool { return repair.ValidJobID(id) }

// jobReport checks one job of status.json; ok is false when a field is not
// what nibfin-host documents.
func jobReport(j runners.HostJob) (HostJobReport, bool) {
	r := HostJobReport{ID: strings.ToLower(j.ID), Repo: j.Repo, Issue: j.Issue, SHA: j.SHA, Stage: j.Stage,
		Provider: j.Provider, State: j.State, Code: j.Code}
	t, err := time.Parse(time.RFC3339, j.StartedAt)
	switch {
	case j.Malformed, err != nil, !ValidJobID(j.ID), !ValidRepo(j.Repo),
		j.Issue < 0, j.SHA != "" && !jobSHAPattern.MatchString(j.SHA), !ValidJobStage(j.Stage),
		j.State != "running" && j.State != "held" && j.State != "waiting", j.Code != "" && !jobCodePattern.MatchString(j.Code),
		j.Provider != "" && !providerPattern.MatchString(j.Provider):
		return HostJobReport{}, false
	}
	r.StartedAt = t.UTC().Format(time.RFC3339)
	if j.State == "held" {
		r.Reason = oneLine(j.Reason)
	}
	return r, true
}

// oneLine makes outside text safe to show in a terminal or on a page: each
// run of whitespace and control characters, line breaks included, becomes one
// space, and the bidirectional controls, which can reorder the text a reader
// sees, are removed. The text is not shortened, since a job's next step is at
// its end.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Bidi_Control, r):
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s)
	// Fields splits at whitespace, the Unicode line and paragraph
	// separators among it.
	return strings.Join(strings.Fields(s), " ")
}

// providerPattern is a provider name as settings.json keys it.
var providerPattern = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

// NibfinHostProbe is the first read of the gh user's nibfin-host: its State
// and, when it is unknown, why. Report reads the rest from it.
type NibfinHostProbe struct {
	State string
	// Error says why State is unknown.
	Error *Error

	user      int64
	h         runnerHost
	detectErr error
	n         *nfHost
}

// ProbeNibfinHost reads whether this host has nibfin-host settings for the
// gh user id user. It never starts a stopped machine.
func ProbeNibfinHost(ctx context.Context, user int64) *NibfinHostProbe {
	p := &NibfinHostProbe{user: user, State: HostUnknown}
	h, err := detectHost(ctx)
	if err != nil {
		p.detectErr, p.Error = err, AsError(err)
		return p
	}
	p.h = h
	if h.NeedsStart() {
		p.Error = AsError(Errorf(CodeMachineStopped, "%s is stopped; status does not start it; start it (podman machine start) to see nibfin-host", h.Describe()))
		return p
	}
	n, err := loadHost(ctx, h, user)
	if err != nil {
		p.Error = AsError(err)
		return p
	}
	p.n = n
	if in, ok := n.inst(); ok && (in.Settings != nil || in.SettingsErr != "") {
		p.State = HostPresent
	} else {
		p.State = HostAbsent
	}
	return p
}

// UnreadNibfinHost is the probe of a host whose nibfin-host cannot be told
// because err kept the gh user unread. Its State is unknown and its Report
// reads nothing, with err in the host's parts.
func UnreadNibfinHost(err error) *NibfinHostProbe {
	return &NibfinHostProbe{State: HostUnknown, Error: AsError(err), detectErr: err}
}

// Report reads the host report from the probe: the host, memory, autostart,
// the memory budget, the provider logins and nibfinHost. The login check runs the image of the
// nibfin-host settings.
func (p *NibfinHostProbe) Report(ctx context.Context) HostReport {
	rep, running := hostBase(ctx, p.h, p.detectErr)
	unknown := NibfinHostReport{Slots: []HostSlot{}, Jobs: []HostJobReport{}, Error: p.Error}
	if !running {
		rep.NibfinHost = &unknown
		return rep
	}
	if rep.Memory.Error == nil {
		rep.Memory.Budget = budgetReport(ctx, p.h, p.n, p.Error, rep.Memory)
	}
	var image func() (string, error)
	if p.n == nil {
		rep.NibfinHost = &unknown
		image = func() (string, error) {
			return "", Errorf(CodeImageUnresolved, "nibfin-host on %s could not be read, so the image the login check runs is unknown", p.h.Describe())
		}
	} else {
		nh := p.n.report(ctx)
		rep.NibfinHost = &nh
		image = func() (string, error) {
			if nh.Image == "" {
				return "", Errorf(CodeImageUnresolved, "%s has no nibfin-host image for this gh user to check the login with; run gh nibfin station add", p.h.Describe())
			}
			return nh.Image, nil
		}
	}
	for _, pv := range providerTable {
		rep.Providers = append(rep.Providers, readProvider(ctx, p.h, pv, image))
	}
	return rep
}

// ConnectionKey is the host key of one of the station's own connections.
type ConnectionKey struct {
	Installation int64
	// Kind is own for the default connection and the other connections of
	// the host's user.
	Kind string
	Key  string
}

// Keys reads into memory the keys of the default connection, which is first,
// and of the host user's own connections, for the Worker reads. Hosting
// connections are left out: their keys may not read the Worker. A key is
// never part of a report or an error.
func (p *NibfinHostProbe) Keys(ctx context.Context) ([]ConnectionKey, error) {
	if p.State != HostPresent || p.n == nil {
		return nil, Errorf(CodeWorkerMissing, "this host has no nibfin-host for the gh user, so there is no host key")
	}
	if Nibfin == nil {
		return nil, errNoLookup()
	}
	again := Errorf(CodeWorkerMissing, "%s has no host key; run gh nibfin station add", runners.HostName(p.user))
	set, err := p.n.settings()
	if err != nil {
		return nil, err
	}
	if set == nil {
		return nil, again
	}
	stale, err := staleSettings(set)
	if err != nil {
		return nil, Errorf(CodeInvalidArgument, "%s/settings.json: %v", p.n.dir(), err)
	}
	if stale {
		return nil, Errorf(CodeWorkerMissing, "this station is registered with a Worker gh nibfin no longer uses; run gh nibfin station add claude")
	}
	var out []ConnectionKey
	if in, _ := p.n.inst(); set.Worker != "" && in.Key {
		key, err := p.n.readKey(ctx, CodePodmanFailed)
		if err != nil {
			return nil, err
		}
		out = append(out, ConnectionKey{Installation: set.Installation, Kind: runners.KindOwn, Key: key})
	}
	conns, err := set.Connections()
	if err != nil {
		return nil, Errorf(CodeInvalidArgument, "%s/settings.json: %v", p.n.dir(), err)
	}
	for _, c := range conns {
		if !c.Own() {
			continue
		}
		key, err := p.n.connectionKey(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		if key != "" {
			out = append(out, ConnectionKey{Installation: c.Installation, Kind: runners.KindOwn, Key: key})
		}
	}
	if len(out) == 0 {
		return nil, again
	}
	return out, nil
}

// report is the nibfin-host part from the settings and, while the service
// runs, from status.json.
func (n *nfHost) report(ctx context.Context) NibfinHostReport {
	r := n.baseReport()
	if r.Error != nil {
		return r
	}
	if in, ok := n.inst(); !ok || !in.Running() {
		return r
	}
	Checking(ctx, "nibfin-host status")
	out, _, err := hostScript(ctx, n.h, CodePodmanFailed, "read nibfin-host status", nfStatusScript, nil, "", n.uid())
	if err != nil {
		r.Error = AsError(err)
		return r
	}
	st, err := runners.DecodeStatus([]byte(out))
	if err != nil {
		r.Error = AsError(Wrap(CodePodmanFailed, err))
		return r
	}
	return r.withStatus(st)
}

// baseReport is the nibfin-host part the settings and the service give.
func (n *nfHost) baseReport() NibfinHostReport {
	in, ok := n.inst()
	installed := ok && (in.Settings != nil || in.SettingsErr != "")
	r := NibfinHostReport{Installed: &installed, Slots: []HostSlot{}, Jobs: []HostJobReport{}}
	if !ok {
		return r
	}
	r.Service = in.Active
	set, err := n.settings()
	if err != nil {
		r.Error = AsError(err)
		return r
	}
	if set == nil {
		return r
	}
	r.Image, r.Worker, r.Name = set.Image, set.Worker, set.Name
	// A station limited to named repositories has no default connection, so
	// its Worker and link are those of its only connection.
	if conns, err := set.Connections(); err == nil && set.Worker == "" && len(conns) == 1 && conns[0].Limited {
		r.Worker, r.linkID = conns[0].Worker, conns[0].ID
	}
	names := set.ProviderNames()
	for _, name := range names {
		r.Slots = append(r.Slots, HostSlot{Provider: name, Total: set.Count()})
	}
	if len(names) > 0 {
		r.Shared, r.JobsAuto = &HostSlotCount{Total: set.Count()}, set.JobsAuto
	}
	return r
}

// withStatus adds what status.json says: the Worker link, each slot's busy
// count and the jobs whose fields are valid. A slot only status.json names
// is added with its total there.
func (r NibfinHostReport) withStatus(st runners.HostStatus) NibfinHostReport {
	r.Slots = append([]HostSlot{}, r.Slots...)
	r.Jobs, r.WaitingJobs = []HostJobReport{}, nil
	state, since := st.Worker.State, st.Worker.Since
	if r.linkID != "" {
		// A connection has a state only, without the time it became so.
		c, _ := st.Connection(r.linkID)
		state, since = c.Worker.State, ""
	}
	if state != "" {
		r.Link = &HostLink{State: state, Since: since}
	}
	if r.Name == "" {
		r.Name = st.Name
	}
	if v := st.Verification; v != nil {
		r.Verification = &HostSlotCount{Total: max(v.Total, 0), Busy: max(v.Busy, 0)}
	}
	seen := map[string]bool{}
	for i := range r.Slots {
		seen[r.Slots[i].Provider] = true
		r.Slots[i].Busy = st.BusyOf(r.Slots[i].Provider)
	}
	if r.Shared != nil {
		shared := *r.Shared
		if st.Shared != nil {
			shared.Busy = max(st.Shared.Busy, 0)
		} else {
			// An earlier status counts the busy jobs by provider only.
			shared.Busy = 0
			for _, c := range st.Slots {
				shared.Busy += max(c.Busy, 0)
			}
		}
		r.Shared = &shared
	}
	for name, c := range st.Slots {
		if !seen[name] && providerPattern.MatchString(name) {
			r.Slots = append(r.Slots, HostSlot{Provider: name, Total: c.Total, Busy: c.Busy})
		}
	}
	bad := 0
	for _, j := range st.Jobs {
		switch jr, ok := jobReport(j); {
		case !ok:
			bad++
		case jr.State == "waiting":
			r.WaitingJobs = append(r.WaitingJobs, jr)
		default:
			r.Jobs = append(r.Jobs, jr)
		}
	}
	if bad > 0 {
		r.Error = AsError(Errorf(CodePodmanFailed, "nibfin-host status lists %d job(s) with fields that are not valid; they are left out", bad))
	}
	return r
}

// MaxJobLog is the most of a job log JobLog returns; above it the end is
// kept.
const MaxJobLog = 1 << 20

// JobLog reads the log of the gh user's job id through nibfin-host's own
// CLI (nibfin host log). Above MaxJobLog bytes only the end is returned and
// cut is true. A log nibfin-host does not have is host_log_missing; a
// stopped machine is machine_stopped and is not started.
func JobLog(ctx context.Context, user int64, id string) (text string, cut bool, err error) {
	if !ValidJobID(id) {
		return "", false, Errorf(CodeInvalidArgument, "the job id %q is not a UUID", id)
	}
	h, err := detectHost(ctx)
	if err != nil {
		return "", false, err
	}
	if h.NeedsStart() {
		return "", false, Errorf(CodeMachineStopped, "%s is stopped; the Dashboard does not start it; start it (podman machine start) to read the job log", h.Describe())
	}
	out := &tailWriter{max: MaxJobLog}
	var stderr bytes.Buffer
	c := h.Shell(ctx, nfLogScript, runners.HostKey(user), strings.ToLower(id))
	c.Stdout, c.Stderr = out, &limitedWriter{w: &stderr, n: 4096}
	if err := c.Run(); err != nil {
		if ctx.Err() != nil {
			return "", false, Errorf(CodeCancelled, "cancelled")
		}
		msg := stderrText(err, &stderr)
		if strings.Contains(msg, "HOST_LOG_MISSING") {
			return "", false, Errorf(CodeHostLogMissing, "%s", msg)
		}
		return "", false, Errorf(CodePodmanFailed, "read the log of job %s on %s: %s", id, h.Describe(), msg)
	}
	return string(bytes.ToValidUTF8(out.b, []byte("�"))), out.cut, nil
}

// tailWriter keeps the last max bytes written to it.
type tailWriter struct {
	b   []byte
	max int
	cut bool
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if over := len(t.b) - t.max; over > 0 {
		t.b = append(t.b[:0], t.b[over:]...)
		t.cut = true
	}
	return len(p), nil
}

// FollowNibfinHost follows the gh user's nibfin-host push feed (nibfin
// host status --follow) and calls send with the nibfin-host report each
// time status.json changes. There is no timer: it returns when the feed
// ends or fails, with why, or nil once ctx ends. A host without the user's
// running nibfin-host returns at once with why.
func FollowNibfinHost(ctx context.Context, user int64, send func(NibfinHostReport)) error {
	p := ProbeNibfinHost(ctx, user)
	switch {
	case p.State == HostUnknown:
		return p.Error
	case p.State == HostAbsent:
		return Errorf(CodeNotFound, "this host has no nibfin-host for the gh user; run gh nibfin station add")
	}
	base := p.n.baseReport()
	if in, _ := p.n.inst(); !in.Running() {
		return Errorf(CodePodmanFailed, "%s is %s, so it pushes no status", runners.HostService(user), in.Active)
	}
	c := p.h.Shell(ctx, nfStatusScript, p.n.uid(), "--follow")
	out, err := c.StdoutPipe()
	if err != nil {
		return Errorf(CodePodmanFailed, "follow nibfin-host status: %v", err)
	}
	var stderr bytes.Buffer
	c.Stderr = &limitedWriter{w: &stderr, n: 4096}
	if err := c.Start(); err != nil {
		return Errorf(CodePodmanFailed, "follow nibfin-host status: %v", err)
	}
	werr := runners.WatchStatus(out, func(s runners.HostStatus) bool {
		send(base.withStatus(s))
		return false
	})
	if c.Process != nil {
		_ = c.Process.Kill()
	}
	_, _ = io.Copy(io.Discard, out)
	_ = c.Wait()
	switch {
	case ctx.Err() != nil:
		return nil
	case errors.Is(werr, io.EOF):
		return Errorf(CodePodmanFailed, "nibfin host status --follow of %s ended: %s", runners.HostName(user), stderrText(werr, &stderr))
	}
	return Wrap(CodePodmanFailed, werr)
}
