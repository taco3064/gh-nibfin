package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

// The text of status on the Worker path (Proposal R5.43, R5.44, R5.49,
// R5.90): this host's nibfin-host, each Worker read, the note of the gist
// source, each Issue's jobs, and in the repository view the registration
// and the last job.

// nibfinOf is the routing of a status Result; ok is false on the earlier
// path.
func nibfinOf(r op.Result) (status.NibfinReport, bool) {
	n, _ := r["nibfin"].(status.NibfinReport)
	return n, n.Path == status.PathWorker
}

// writeNibfinHost prints this host's nibfin-host. An unknown host is never
// shown as one without nibfin-host.
func writeNibfinHost(w io.Writer, n status.NibfinReport, h *op.NibfinHostReport) {
	switch {
	case n.Host == op.HostUnknown:
		e := n.HostError
		if e == nil && h != nil {
			e = h.Error
		}
		if e != nil {
			fmt.Fprintf(w, "nibfin-host: unknown: %s: %s\n", e.Code, clean(e.Error()))
		} else {
			fmt.Fprintln(w, "nibfin-host: unknown")
		}
		return
	case h == nil || h.Installed == nil || !*h.Installed:
		fmt.Fprintln(w, "nibfin-host: none on this machine (gh nibfin runner add sets it up)")
		return
	}
	link := "not running"
	if h.Link != nil {
		link = clean(h.Link.State)
		if h.Link.Since != "" {
			link += " since " + clean(h.Link.Since)
		}
	}
	fmt.Fprintf(w, "nibfin-host: %s %s, image %s, Worker %s\n", clean(h.Name), clean(h.Service), shortImage(h.Image), link)
	if len(h.Slots) == 0 {
		fmt.Fprintln(w, "  slots: none")
	}
	for _, s := range h.Slots {
		fmt.Fprintf(w, "  slots %s: %d busy of %d\n", clean(s.Provider), s.Busy, s.Total)
	}
	for _, j := range h.Jobs {
		fmt.Fprintf(w, "  job %s  %s  %s since %s%s\n", jobSubject(j.Repo, j.Issue, j.SHA), clean(j.Stage), clean(j.State), clean(j.StartedAt), heldCode(j.Code))
	}
	writeErr(w, "nibfin-host", h.Error)
}

func heldCode(code string) string {
	if code == "" {
		return ""
	}
	return " (" + clean(code) + ")"
}

// jobSubject is OWNER/REPO#N, or OWNER/REPO@<commit> for a job about a
// commit.
func jobSubject(repo string, issue int, sha string) string {
	if issue > 0 {
		return fmt.Sprintf("%s#%d", clean(repo), issue)
	}
	if len(sha) > 12 {
		sha = sha[:12]
	}
	return clean(repo) + "@" + clean(sha)
}

// writeWorkers prints each Worker read and the note of the gist source.
func writeWorkers(w io.Writer, n status.NibfinReport) {
	writeErr(w, "nibfin", n.Error)
	for _, wr := range n.Workers {
		owner := ""
		if wr.Owner != "" {
			owner = " (" + clean(wr.Owner) + ")"
		}
		fmt.Fprintf(w, "Worker %s%s\n", clean(wr.URL), owner)
		if q := wr.Queue; q != nil {
			fmt.Fprintf(w, "  queue: %d queued, %d running; hosts: %d of %d online\n", q.Queued, q.Running, q.HostsOnline, q.HostsTotal)
		}
		writeErr(w, "  queue", wr.QueueError)
		if wr.QueueError == nil || wr.StatusError == nil || wr.StatusError.Code != wr.QueueError.Code {
			writeErr(w, "  job records", wr.StatusError)
		}
		if len(wr.Repos) == 0 && wr.ReposError == nil {
			fmt.Fprintln(w, "  registered: none (gh nibfin init registers a repository)")
		}
		for _, r := range wr.Repos {
			fmt.Fprintf(w, "  registered: %s%s\n", clean(r.Repo), byAt(r.By, r.At))
		}
		writeErr(w, "  registered", wr.ReposError)
	}
	if n.Note != "" {
		fmt.Fprintf(w, "note: %s\n", clean(n.Note))
	}
}

func byAt(by, at string) string {
	var parts []string
	if by != "" {
		parts = append(parts, "by "+clean(by))
	}
	if at != "" {
		parts = append(parts, "at "+clean(at))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, " ") + ")"
}

// writeJobs prints an Issue's jobs.
func writeJobs(w io.Writer, is status.Issue) {
	for _, j := range is.Jobs {
		switch j.State {
		case "done":
			fmt.Fprintf(w, "    job %s %s on %s, %s to %s\n", clean(j.Stage), clean(j.Result), clean(j.Host), clean(j.StartedAt), clean(j.EndedAt))
		default:
			fmt.Fprintf(w, "    job %s %s here since %s%s (log: gh nibfin dashboard)\n", clean(j.Stage), clean(j.State), clean(j.StartedAt), heldCode(j.Code))
		}
	}
	writeErr(w, "    jobs", is.JobsError)
}

// writeRegistration prints the repository view's registration and last job.
func writeRegistration(w io.Writer, r op.Result) {
	switch reg, _ := r["registered"].(bool); {
	case r["registered"] == nil:
	case reg:
		ri, _ := r["registration"].(status.Registration)
		fmt.Fprintf(w, "registered: yes%s\n", byAt(ri.By, ri.At))
	default:
		fmt.Fprintln(w, "registered: no (gh nibfin init registers it)")
	}
	writeErr(w, "registered", errOf(r["registeredError"]))
	if last, ok := r["lastJob"].(status.WorkerRecord); ok {
		fmt.Fprintf(w, "last job: %s %s %s on %s at %s\n", jobSubject(last.Repo, last.Issue, last.SHA), clean(last.Stage), clean(last.Result), clean(last.Host), clean(last.EndedAt))
	} else if r["lastJobError"] == nil {
		fmt.Fprintln(w, "last job: none in the last 24 hours")
	}
	writeErr(w, "last job", errOf(r["lastJobError"]))
}
