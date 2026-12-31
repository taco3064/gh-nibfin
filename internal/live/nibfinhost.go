package live

import (
	"context"
	"sync"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

// The local changes come from nibfin-host's own push feed (nibfin host
// status --follow, Proposal R9.23): each new status.json is sent as a
// nibfinHost event, and a job that starts, ends, changes state or is held
// for a new reason re-reads its Issue. A job that ends or changes state, or
// begins to wait for a free place, also re-reads the Workers once, first, so
// the Issue gets what the Worker now says: its record, or the job's place in
// the queue. The feed is not restarted on a timer; the next stream starts it
// again.

// startLocal starts following local changes the way the first snapshot's
// routing calls for: this host's nibfin-host is followed; without one there
// is nothing to follow, and an unreadable host says why.
func (w *watcher) startLocal(ctx context.Context, wg *sync.WaitGroup) {
	w.mu.Lock()
	n := w.v.nr
	w.mu.Unlock()
	switch {
	case n.Host == op.HostPresent && w.d.FollowHost != nil:
		w.startFollow(ctx, wg)
	case n.Host == op.HostUnknown:
		off := false
		w.send(Event{Event: "nibfinHost", Watching: &off, Error: n.HostError})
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
			keys, workers := jobChanges(prev, &rep)
			if len(keys) > 0 || workers {
				w.mu.Lock()
				w.nibfinDirty = w.nibfinDirty || workers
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

// jobChanges compares the jobs, waiting ones included, of two nibfin-host
// reports: the Issues (owner/repo#n, lower case) whose jobs started, ended,
// changed state or code, or are held for a new reason, and whether to read the
// Workers again. They are read when a job ended or changed state or code, and
// when a job not listed before is waiting for a free place, since only the
// Worker's answer can show that in its Issue. A new job that runs at once, or
// a new reason alone, gives the Worker nothing new to read.
func jobChanges(prev, cur *op.NibfinHostReport) (keys []string, workers bool) {
	before := map[string]op.HostJobReport{}
	if prev != nil {
		for _, j := range listed(prev) {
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
	for _, j := range listed(cur) {
		b, had := before[j.ID]
		delete(before, j.ID)
		switch {
		case !had && prev != nil:
			add(j)
			workers = workers || j.State == "waiting"
		case had && (b.State != j.State || b.Code != j.Code):
			add(j)
			workers = true
		case had && b.Reason != j.Reason:
			add(j)
		}
	}
	for _, j := range before {
		add(j)
		workers = true
	}
	return keys, workers
}

// listed are all the jobs of a report, the waiting ones last.
func listed(r *op.NibfinHostReport) []op.HostJobReport {
	return append(append([]op.HostJobReport{}, r.Jobs...), r.WaitingJobs...)
}

// withJobs gives a re-read Issue its jobs, from the Worker report and the
// nibfin-host report Watch holds.
func withJobs(v view, repo string, is status.Issue) status.Issue {
	is.Jobs, is.JobsError = status.IssueJobs(&v.nr, v.nh, repo, is.Number)
	return is
}

// refreshNibfin re-reads the Workers once and sends the new report.
func (w *watcher) refreshNibfin(ctx context.Context) {
	if w.d.ReadNibfin == nil {
		return
	}
	n := w.d.ReadNibfin(ctx)
	if ctx.Err() != nil {
		return
	}
	w.mu.Lock()
	w.v.nr = n
	w.mu.Unlock()
	w.send(Event{Event: "nibfin", Nibfin: &n})
}
