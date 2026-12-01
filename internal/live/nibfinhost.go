package live

import (
	"context"
	"strings"
	"sync"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

// On status's Worker path the local changes come from nibfin-host's own
// push feed (nibfin host status --follow, Proposal R9.23) instead of podman
// events: each new status.json is sent as a nibfinHost event, and a job
// that starts, ends or changes state re-reads its Issue. A job that ends or
// changes state also re-reads the Worker once, so the Issue gets the
// Worker's new record. The feed is not restarted on a timer; the next
// stream starts it again.

// The ways Watch follows local changes, chosen from the first snapshot.
const (
	localPodman = iota // podman events, on the earlier path
	localHost          // nibfin-host's push feed
	localNone          // nothing: no nibfin-host here, or it is unreadable
)

// startLocal starts following local changes the way the first snapshot's
// routing calls for. An unreadable host follows nothing and says why.
func (w *watcher) startLocal(ctx context.Context, wg *sync.WaitGroup) {
	w.mu.Lock()
	n := w.v.nr
	w.mu.Unlock()
	switch {
	case n.Path != status.PathWorker:
		w.local = localPodman
		w.startPodman(ctx, wg)
	case n.Host == op.HostPresent && w.d.FollowHost != nil:
		w.local = localHost
		w.startFollow(ctx, wg)
	case n.Host == op.HostUnknown:
		w.local = localNone
		off := false
		w.send(Event{Event: "nibfinHost", Watching: &off, Error: n.HostError})
	default:
		w.local = localNone
	}
}

// startFollow follows nibfin-host's feed in the background until it ends
// or ctx does; the end arrives on hostDone.
func (w *watcher) startFollow(ctx context.Context, wg *sync.WaitGroup) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		err := w.d.FollowHost(ctx, func(rep op.NibfinHostReport) {
			w.mu.Lock()
			prev := w.v.nh
			w.v.nh = &rep
			w.mu.Unlock()
			on := true
			w.send(Event{Event: "nibfinHost", Watching: &on, NibfinHost: &rep})
			keys, ended := jobChanges(prev, &rep)
			if len(keys) > 0 || ended {
				w.mu.Lock()
				w.nibfinDirty = w.nibfinDirty || ended
				w.mu.Unlock()
				w.mark(false, keys...)
			}
		})
		select {
		case w.hostDone <- err:
		case <-ctx.Done():
		}
	}()
}

// hostEnded sends that the feed is no longer followed, and why.
func (w *watcher) hostEnded(err error) {
	off := false
	e := op.AsError(err)
	if e == nil {
		e = op.AsError(op.Errorf(op.CodePodmanFailed, "nibfin host status --follow ended"))
	}
	w.send(Event{Event: "nibfinHost", Watching: &off, Error: e})
}

// jobChanges compares two nibfin-host reports: the Issues (owner/repo#n,
// lower case) whose jobs started, ended or changed state, and whether any
// job ended or changed state.
func jobChanges(prev, cur *op.NibfinHostReport) (keys []string, ended bool) {
	before := map[string]op.HostJobReport{}
	if prev != nil {
		for _, j := range prev.Jobs {
			before[j.ID] = j
		}
	}
	seen := map[string]bool{}
	add := func(j op.HostJobReport) {
		if j.Issue <= 0 {
			return
		}
		if k := key(j.Repo, j.Issue); !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for _, j := range cur.Jobs {
		b, had := before[j.ID]
		delete(before, j.ID)
		switch {
		case !had && prev != nil:
			add(j)
		case had && (b.State != j.State || b.Code != j.Code):
			add(j)
			ended = true
		}
	}
	for _, j := range before {
		add(j)
		ended = true
	}
	return keys, ended
}

// withJobs gives a re-read Issue its jobs on the Worker path, from the
// Worker report and the nibfin-host report Watch holds.
func withJobs(v view, repo string, is status.Issue) status.Issue {
	if v.nr.Path != status.PathWorker {
		return is
	}
	is.Jobs, is.JobsError = status.IssueJobs(&v.nr, v.nh, repo, is.Number)
	return is
}

// refreshNibfin re-reads the Workers once and sends the new report.
func (w *watcher) refreshNibfin(ctx context.Context) {
	if w.d.ReadNibfin == nil {
		return
	}
	n := w.d.ReadNibfin(ctx)
	if ctx.Err() != nil || !strings.EqualFold(n.Path, status.PathWorker) {
		return
	}
	w.mu.Lock()
	w.v.nr = n
	w.mu.Unlock()
	w.send(Event{Event: "nibfin", Nibfin: &n})
}
