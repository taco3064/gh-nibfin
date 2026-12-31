package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

// The text of what status reads from nibfin-host and the Nibfin Workers
// (Proposal R5.43, R5.44, R5.49, R5.90, R7.14): this host's nibfin-host,
// each Worker read with its queued and running jobs and diagnostics, the
// note of the gist source, each Issue's jobs, and in the repository view the
// registration and the last job.

// nibfinOf is the routing and the Workers of a status Result.
func nibfinOf(r op.Result) status.NibfinReport {
	n, _ := r["nibfin"].(status.NibfinReport)
	return n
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
		fmt.Fprintln(w, "nibfin-host: none on this machine (gh nibfin station add sets it up)")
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
	if c := h.Shared; c != nil {
		how := "fixed"
		if h.JobsAuto {
			how = "automatic"
		}
		var each []string
		for _, s := range h.Slots {
			each = append(each, fmt.Sprintf("%s %d", clean(s.Provider), s.Busy))
		}
		fmt.Fprintf(w, "  station: %d concurrent jobs (%s), %d busy (%s)\n", c.Total, how, c.Busy, strings.Join(each, ", "))
	} else {
		fmt.Fprintln(w, "  jobs: none")
	}
	if v := h.Verification; v != nil {
		fmt.Fprintf(w, "  verification jobs: %d busy of %d\n", v.Busy, v.Total)
	}
	for _, j := range h.Jobs {
		fmt.Fprintf(w, "  job %s  %s  %s since %s%s\n", jobSubject(j.Repo, j.Issue, j.SHA), clean(j.Stage), clean(j.State), clean(j.StartedAt), heldCode(j.Code))
		writeHeldReason(w, "    ", j.State, j.Reason)
	}
	for _, j := range h.WaitingJobs {
		fmt.Fprintf(w, "  job %s  %s  waiting since %s: %s\n", jobSubject(j.Repo, j.Issue, j.SHA), clean(j.Stage), clean(j.StartedAt), waitingText["STATION_FULL"])
	}
	writeErr(w, "nibfin-host", h.Error)
}

func heldCode(code string) string {
	if code == "" {
		return ""
	}
	return " (" + clean(code) + ")"
}

// writeHeldReason prints why a held job is held on its own line below the
// job's, since it can be long. A job without a reason gets no line.
func writeHeldReason(w io.Writer, indent, state, reason string) {
	if state == "held" && reason != "" {
		fmt.Fprintf(w, "%sreason: %s\n", indent, clean(reason))
	}
}

// jobSubject is OWNER/REPO#N, OWNER/REPO@<commit> for a job about a commit,
// or OWNER/REPO alone for a job with neither, as a verify job is.
func jobSubject(repo string, issue int, sha string) string {
	if issue > 0 {
		return fmt.Sprintf("%s#%d", clean(repo), issue)
	}
	if sha == "" {
		return clean(repo)
	}
	if len(sha) > 12 {
		sha = sha[:12]
	}
	return clean(repo) + "@" + clean(sha)
}

// writeWorkers prints each Worker read and the note of the gist source.
func writeWorkers(w io.Writer, n status.NibfinReport) {
	writeErr(w, "nibfin", n.Error)
	if len(n.Workers) > 0 {
		build := ""
		if n.Build != "" {
			build = " (build " + clean(n.Build) + ")"
		}
		fmt.Fprintf(w, "Nibfin Worker %s%s\n", clean(n.Workers[0].URL), build)
		writeErr(w, "  build", n.BuildError)
	}
	// A limited station reads nothing of its installation.
	installations := n.Workers
	if n.Limited {
		installations = nil
	}
	for _, wr := range installations {
		switch {
		case wr.Owner != "":
			fmt.Fprintf(w, "installation %d (%s)\n", wr.Installation, clean(wr.Owner))
		case wr.Installation != 0:
			fmt.Fprintf(w, "installation %d\n", wr.Installation)
		}
		if q := wr.Queue; q != nil {
			verification := ""
			if v := q.Verification; v != nil {
				verification = fmt.Sprintf("; verification jobs: %d busy of %d", v.Busy, v.Total)
			}
			if c := q.Shared; c != nil {
				verification = fmt.Sprintf("; concurrent jobs: %d busy of %d", c.Busy, c.Total) + verification
			}
			fmt.Fprintf(w, "  queue: %d queued, %d running; stations: %d of %d online%s\n", q.Queued, q.Running, q.HostsOnline, q.HostsTotal, verification)
			writeSharedStations(w, q.SharedStations)
		}
		writeQueue(w, wr)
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

// waitingText is a Worker's waiting codes in words; the Dashboard uses the
// same ones (dashboard/src/lib/nibfin.ts).
var waitingText = map[string]string{
	"EARLIER_JOB":  "waits for an earlier job of the same Issue, commit or verification line",
	"NO_HOST":      "waits for a station that may run it to connect",
	"NO_FREE_SLOT": "waits for a free job on a connected station",
	"HOST_OFFLINE": "waits for this station to come back, or to be taken back after the offline limit",
	"NEXT_EVENT":   "starts with the next event the Worker handles",
	"STATION_FULL": "waits for a free place on this station",
}

// writeSharedStations prints one line for each station whose places another
// account shares, with what is known of this account's jobs there and of the
// whole station's job limit.
func writeSharedStations(w io.Writer, stations []status.SharedStation) {
	for _, s := range stations {
		var parts []string
		if c := s.Shared; c != nil {
			parts = append(parts, fmt.Sprintf("%d busy of %d concurrent jobs for this account", c.Busy, c.Total))
		}
		parts = append(parts, "places shared with another account")
		if s.JobLimit != nil {
			parts = append(parts, fmt.Sprintf("job limit of the whole station: %d", *s.JobLimit))
		}
		fmt.Fprintf(w, "  station %s: %s\n", clean(s.Name), strings.Join(parts, "; "))
	}
}

// resultText is a finished job's result in words. A job whose Issue someone
// else closed while it ran stopped, it did not fail; the Dashboard uses the
// same words (dashboard/src/lib/nibfin.ts). Any other result is shown as it is.
func resultText(result string) string {
	if result == "ISSUE_CLOSED" {
		return "stopped: Issue closed"
	}
	return clean(result)
}

// writeQueue prints a Worker's queued and running jobs in its order, why
// any were left out, and its diagnostics. An empty or unread list prints
// nothing: the counts above already say how many jobs there are.
func writeQueue(w io.Writer, wr status.WorkerReport) {
	for _, j := range wr.Jobs {
		state := clean(j.State)
		if j.Host != "" && j.Online != nil {
			link := "offline"
			if *j.Online {
				link = "online"
			}
			state += fmt.Sprintf(" on %s (%s)", clean(j.Host), link)
		}
		if j.Station != "" {
			state += " on " + clean(j.Station)
		}
		if j.Waiting != "" {
			why, known := waitingText[j.Waiting]
			if !known {
				why = clean(j.Waiting)
			}
			state += ": " + why
		}
		fmt.Fprintf(w, "  job %s  %s  %s\n", jobSubject(j.Repo, j.Issue, j.SHA), clean(j.Stage), state)
	}
	writeErr(w, "  jobs", wr.JobsError)
	for _, d := range wr.Diagnostics {
		fmt.Fprintf(w, "  diagnostic %s: %s (%s)\n", clean(d.Repo), clean(d.Message), clean(d.Code))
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
			fmt.Fprintf(w, "    job %s %s on %s, %s to %s\n", clean(j.Stage), resultText(j.Result), clean(j.Host), clean(j.StartedAt), clean(j.EndedAt))
		default:
			fmt.Fprintf(w, "    job %s %s here since %s%s (log: gh nibfin dashboard)\n", clean(j.Stage), clean(j.State), clean(j.StartedAt), heldCode(j.Code))
			writeHeldReason(w, "      ", j.State, j.Reason)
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
		fmt.Fprintf(w, "last job: %s %s %s on %s at %s\n", jobSubject(last.Repo, last.Issue, last.SHA), clean(last.Stage), resultText(last.Result), clean(last.Host), clean(last.EndedAt))
	} else if r["lastJobError"] == nil {
		fmt.Fprintln(w, "last job: none in the last 24 hours")
	}
	writeErr(w, "last job", errOf(r["lastJobError"]))
}
