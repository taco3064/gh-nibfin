// Package live keeps the Dashboard's person view current. It follows the
// push feed of this host's nibfin-host, checks the assigned Issues on
// GitHub with conditional requests, re-reads what changed, and sends each
// change as an Event. It only reads: dispatch stays event-driven in Core,
// and no job connects back.
package live

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cli/go-gh/v2/pkg/auth"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

// interval is the poll tick. A probe is checked at most once per tick, and
// not before its x-poll-interval or Retry-After has passed.
const interval = 30 * time.Second

// Tests replace these.
var (
	now         = time.Now
	defaultHost = auth.DefaultHost
	newTicker   = func(d time.Duration) (<-chan time.Time, func()) {
		t := time.NewTicker(d)
		return t.C, t.Stop
	}
)

// Deps are the operation entry points Watch reads through.
type Deps struct {
	// Status is the status entry point; Watch reads the person view with it.
	Status func(op.RepoParams) op.Operation
	// ReadIssue re-reads one person-view Issue (status.ReadIssue).
	ReadIssue func(ctx context.Context, host, user, repo string, number int) (status.Issue, bool, *op.Error)
	// FollowHost follows the gh user's nibfin-host feed on this host
	// (op.FollowNibfinHost) and returns why it ended; ReadNibfin re-reads
	// status's Workers (status.ReadNibfin). Without them nothing local is
	// followed.
	FollowHost func(ctx context.Context, send func(op.NibfinHostReport)) error
	ReadNibfin func(ctx context.Context) status.NibfinReport
}

// Event is one change Watch sends. Event names it:
//
//   - partial: before the stream's first snapshot, the part of the first
//     full read done so far; Loading names what is still being read.
//   - snapshot: a full person-view read; Result is the status --json object.
//   - issue: one re-read Issue of Repo.
//   - checked: every GitHub check succeeded and found nothing new up to At.
//   - nibfinHost: whether nibfin-host's feed is followed (Watching), its
//     new report (NibfinHost) or why it is not followed (Error).
//   - nibfin: the Workers re-read after a local job ended, changed state or
//     began to wait for a free place (Nibfin).
//   - error: a failed GitHub check (Source github) or read (Source status).
//
// At is the server's RFC 3339 time: when a read began, or the oldest last
// successful check.
type Event struct {
	Event      string               `json:"event"`
	At         string               `json:"at,omitempty"`
	Result     op.Result            `json:"result,omitempty"`
	Loading    []string             `json:"loading,omitempty"`
	Repo       string               `json:"repo,omitempty"`
	Issue      *status.Issue        `json:"issue,omitempty"`
	Watching   *bool                `json:"watching,omitempty"`
	Source     string               `json:"source,omitempty"`
	Error      *op.Error            `json:"error,omitempty"`
	NibfinHost *op.NibfinHostReport `json:"nibfinHost,omitempty"`
	Nibfin     *status.NibfinReport `json:"nibfin,omitempty"`
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// ref is a listed Issue.
type ref struct {
	repo   string // OWNER/REPO as the person view lists it
	number int
}

// view is the watch set a snapshot gives.
type view struct {
	host   string
	user   string
	listed map[string]ref // owner/repo#n, lower case
	// nr is the routing and Workers status read; nh this host's
	// nibfin-host as last read or pushed.
	nr status.NibfinReport
	nh *op.NibfinHostReport
}

func viewOf(res op.Result) view {
	v := view{listed: map[string]ref{}}
	v.host, _ = res["githubHost"].(string)
	v.user, _ = res["user"].(string)
	v.nr, _ = res["nibfin"].(status.NibfinReport)
	if hr, ok := res["host"].(op.HostReport); ok {
		v.nh = hr.NibfinHost
	}
	repos, _ := res["repos"].([]status.RepoIssues)
	for _, r := range repos {
		for _, is := range r.Issues {
			v.listed[key(r.Repo, is.Number)] = ref{repo: r.Repo, number: is.Number}
		}
	}
	return v
}

func key(repo string, n int) string { return strings.ToLower(repo + "#" + strconv.Itoa(n)) }

// watcher is one Watch run. The poll loop owns the probes; the read worker
// does every read, one at a time; nibfin-host's feed marks Issues.
type watcher struct {
	d       Deps
	sendMu  sync.Mutex
	sendRaw func(Event)

	mu    sync.Mutex
	v     view
	full  bool            // a full read is pending
	dirty map[string]bool // Issues pending a re-read
	busy  bool            // the worker is reading

	wake    chan struct{} // the worker has pending work
	rebuilt chan struct{} // a snapshot changed the watch set
	// hostDone receives the end of nibfin-host's feed.
	hostDone chan error
	// nibfinDirty is a pending re-read of the Workers.
	nibfinDirty bool

	// Poll loop state.
	g        getter
	gHost    string
	probes   map[string]*probe
	checkedT time.Time
}

func (w *watcher) send(e Event) {
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	w.sendRaw(e)
}

func (w *watcher) sendError(source string, err *op.Error) {
	w.send(Event{Event: "error", Source: source, Error: err})
}

// Watch reads the person view, sends it as a snapshot, and then sends every
// change it sees until ctx ends. send is never called after Watch returns.
// The first read failing as a command (such as no gh login) ends Watch with
// that error; later failures are sent as error events.
func Watch(ctx context.Context, d Deps, send func(Event)) error {
	w := &watcher{
		d: d, sendRaw: send, dirty: map[string]bool{},
		wake: make(chan struct{}, 1), rebuilt: make(chan struct{}, 1), hostDone: make(chan error, 1),
		probes: map[string]*probe{},
	}
	// The assigned Issues' baseline comes before the read, so a change
	// after it is seen by the next check.
	if host, _ := defaultHost(); host != "" {
		w.setHost(ctx, host)
	}
	if err := w.fullRead(ctx, true); err != nil {
		return err
	}
	select {
	case <-w.rebuilt:
	default:
	}
	w.rebuild(ctx)

	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	wg.Add(1)
	go func() { defer wg.Done(); w.work(ctx) }()
	w.startLocal(ctx, &wg)

	tick, stop := newTicker(interval)
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-w.rebuilt:
			w.rebuild(ctx)
		case err := <-w.hostDone:
			w.hostEnded(err)
		case <-tick:
			// A snapshot signals rebuilt before it is sent, so a tick that
			// follows it always sees the rebuilt watch set (#433).
			select {
			case <-w.rebuilt:
				w.rebuild(ctx)
			default:
			}
			w.tick(ctx)
		}
	}
}

// setHost makes the client and the assigned probes for host, and takes the
// probes' baselines.
func (w *watcher) setHost(ctx context.Context, host string) {
	w.gHost, w.g = host, nil
	w.probes = map[string]*probe{}
	g, err := newGetter(host)
	if err != nil {
		w.sendError("github", op.AsError(op.Errorf(op.CodeAuthUnavailable, "cannot use the gh login for %s: %v", host, err)))
		return
	}
	w.g = g
	for _, p := range assignedProbes() {
		w.add(ctx, p)
	}
}

// add takes a new probe's first answer.
func (w *watcher) add(ctx context.Context, p *probe) {
	w.probes[p.id()] = p
	w.run(ctx, p)
}

// rebuild matches the probes to the current watch set: the assigned probes
// of its host. Stopped probes start again.
func (w *watcher) rebuild(ctx context.Context) {
	w.mu.Lock()
	v := w.v
	w.mu.Unlock()
	if v.host != "" && !strings.EqualFold(v.host, w.gHost) {
		w.setHost(ctx, v.host)
	}
	if w.g == nil {
		return
	}
	for _, p := range assignedProbes() {
		if old := w.probes[p.id()]; old != nil && !old.stopped {
			continue
		}
		w.add(ctx, p)
	}
}

// run checks one probe and hands what it found to the worker. It reports
// whether the check succeeded.
func (w *watcher) run(ctx context.Context, p *probe) bool {
	t := now()
	o := p.check(ctx, w.g, t)
	p.failing = o.err != nil
	if o.err != nil {
		p.due = 1
		if o.retry > 0 {
			p.due = ticksFor(o.retry)
		}
		w.sendError("github", o.err)
		return false
	}
	if o.full {
		w.mark(true)
	}
	return true
}

// tick checks every due probe and sends checked when everything due
// succeeded and no read is pending.
func (w *watcher) tick(ctx context.Context) {
	if w.g == nil {
		w.rebuild(ctx)
		if w.g == nil {
			return
		}
	}
	ids := make([]string, 0, len(w.probes))
	for id := range w.probes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	ok := true
	for _, id := range ids {
		p := w.probes[id]
		if p.stopped {
			continue
		}
		if p.due--; p.due > 0 {
			continue
		}
		if !w.run(ctx, p) {
			ok = false
		}
	}
	if !ok || ctx.Err() != nil {
		return
	}
	// A full read that ended during this tick leaves the rebuild signal
	// under the same lock as the end of the read: rebuild then, and check
	// the new watch set on the next tick, not now (#433).
	w.mu.Lock()
	idle := !w.busy && !w.full && len(w.dirty) == 0
	pending := false
	if idle {
		select {
		case <-w.rebuilt:
			pending = true
		default:
		}
	}
	w.mu.Unlock()
	if pending {
		w.rebuild(ctx)
		return
	}
	if !idle {
		return
	}
	var oldest time.Time
	for _, p := range w.probes {
		if p.stopped {
			continue
		}
		if p.ok.IsZero() || p.failing {
			return
		}
		if oldest.IsZero() || p.ok.Before(oldest) {
			oldest = p.ok
		}
	}
	if oldest.After(w.checkedT) {
		w.checkedT = oldest
		w.send(Event{Event: "checked", At: stamp(oldest)})
	}
}

// mark adds a full read or Issues to the pending set and wakes the worker.
func (w *watcher) mark(full bool, keys ...string) {
	w.mu.Lock()
	w.full = w.full || full
	for _, k := range keys {
		w.dirty[k] = true
	}
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// work runs the pending reads, the whole pending set at a time, until ctx
// ends. What arrives during a batch runs in the next one.
func (w *watcher) work(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		}
		w.mu.Lock()
		full, dirty, refresh := w.full, w.dirty, w.nibfinDirty
		w.full, w.dirty, w.busy, w.nibfinDirty = false, map[string]bool{}, true, false
		w.mu.Unlock()

		// A local job that ended, changed state or began to wait re-reads the
		// Workers first, so its Issue gets what they now say; a full read
		// reads them anyway.
		if refresh && !full {
			w.refreshNibfin(ctx)
		}
		w.mu.Lock()
		v := w.v
		w.mu.Unlock()

		if !full {
			keys := make([]string, 0, len(dirty))
			for k := range dirty {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				r, ok := v.listed[k]
				if !ok {
					continue
				}
				t := now()
				is, listed, err := w.d.ReadIssue(ctx, v.host, v.user, r.repo, r.number)
				if ctx.Err() != nil {
					break
				}
				if err != nil {
					w.sendError("status", err)
					continue
				}
				if !listed {
					full = true
					break
				}
				is = withJobs(v, r.repo, is)
				w.send(Event{Event: "issue", At: stamp(t), Repo: r.repo, Issue: &is})
			}
		}
		if full && ctx.Err() == nil {
			if err := w.fullRead(ctx, false); err != nil && ctx.Err() == nil {
				w.sendError("status", op.AsError(err))
			}
		}
		w.mu.Lock()
		w.busy = false
		w.mu.Unlock()
	}
}

// fullRead reads the person view as the status plan route does, sends it
// as a snapshot and updates the watch set. The stream's first read also
// sends each section as it is read, as partial events before the snapshot.
func (w *watcher) fullRead(ctx context.Context, first bool) error {
	t := now()
	if first {
		ctx = status.WithPartial(ctx, func(res op.Result, loading []string) {
			w.send(Event{Event: "partial", At: stamp(t), Result: res, Loading: loading})
		})
	}
	o := w.d.Status(op.RepoParams{})
	p, err := o.Plan(ctx)
	if err != nil {
		return err
	}
	res, err := op.Finish(ctx, o, p, false)
	if err != nil {
		return err
	}
	if res == nil {
		res = op.Result{}
	}
	// The view, the end of the read and the rebuild signal change together
	// under w.mu and before the snapshot, so whatever follows the snapshot
	// sees them (#433).
	w.mu.Lock()
	w.v = viewOf(res)
	w.busy = false
	select {
	case w.rebuilt <- struct{}{}:
	default:
	}
	w.mu.Unlock()
	w.send(Event{Event: "snapshot", At: stamp(t), Result: res})
	return nil
}

// assignedLabels are the labels of the person view's Issues: an open Issue
// assigned to the gh user with either label (status's label:scope,request).
var assignedLabels = []string{"scope", "request"}

// assignedProbes are one assigned probe per label of the person view.
func assignedProbes() []*probe {
	var ps []*probe
	for _, l := range assignedLabels {
		ps = append(ps, &probe{label: l})
	}
	return ps
}
