package cmd

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

// writeStatus renders the status Result as text. --json prints the Result
// itself.
func writeStatus(w io.Writer, r op.Result) {
	n := nibfinOf(r)
	if h, ok := r["host"].(op.HostReport); ok {
		writeHost(w, h)
		writeNibfinHost(w, n, h.NibfinHost)
	}
	writeWorkers(w, n)
	latest, _ := r["latestImage"].(status.LatestImage)
	if latest.Error != nil {
		writeErr(w, "latest image", latest.Error)
	} else {
		fmt.Fprintf(w, "latest image: %s\n", shortImage(latest.Ref))
	}
	// A station limited to named repositories has no Issues to show; the
	// note above says so.
	if n.Limited {
		return
	}

	if repo, ok := r["repo"].(string); ok {
		fmt.Fprintf(w, "\n%s\n", clean(repo))
		writeRegistration(w, r)
		writeErr(w, "  issues", errOf(r["issuesError"]))
		issues, _ := r["issues"].([]status.Issue)
		writeIssues(w, issues)
		return
	}

	who, _ := r["user"].(string)
	host, _ := r["githubHost"].(string)
	if who != "" {
		fmt.Fprintf(w, "\nscope or request Issues assigned to %s on %s:\n", clean(who), clean(host))
	} else {
		fmt.Fprintf(w, "\nscope or request Issues assigned to you on %s:\n", clean(host))
	}
	writeErr(w, "user", errOf(r["userError"]))
	writeErr(w, "issues", errOf(r["issuesError"]))
	repos, _ := r["repos"].([]status.RepoIssues)
	if len(repos) == 0 && r["issuesError"] == nil {
		fmt.Fprintln(w, "  none")
	}
	for _, ri := range repos {
		fmt.Fprintln(w, clean(ri.Repo))
		writeIssues(w, ri.Issues)
	}
	if t, _ := r["truncated"].(bool); t {
		fmt.Fprintln(w, "(search returned only part of the results)")
	}
}

func errOf(v any) *op.Error {
	e, _ := v.(*op.Error)
	return e
}

func writeErr(w io.Writer, part string, e *op.Error) {
	if e != nil {
		fmt.Fprintf(w, "%s: %s: %s\n", part, e.Code, clean(e.Error()))
	}
}

// writeAutostart prints whether the entry that starts the podman machine at
// logon is present.
func writeAutostart(w io.Writer, a op.AutostartReport) {
	what := "task"
	switch {
	case a.Error != nil:
		writeErr(w, "autostart", a.Error)
		return
	case a.Kind == "":
		fmt.Fprintln(w, "autostart: not needed (systemd user services with linger)")
		return
	case !a.Present:
		fmt.Fprintln(w, "autostart: absent")
		return
	case a.Kind == "launchagent":
		what = "LaunchAgent"
	}
	line := fmt.Sprintf("autostart: %s %q present", what, clean(a.Name))
	if !a.Current {
		line += " (outdated: run gh nibfin station add)"
	}
	fmt.Fprintln(w, line)
}

// writeHost prints the host part.
func writeHost(w io.Writer, h op.HostReport) {
	if h.Host.Error != nil {
		writeErr(w, "host", h.Host.Error)
	} else {
		state := "stopped"
		if h.Host.Running {
			state = "running"
		}
		name := h.Host.Describe
		if h.Host.VMType != "" {
			name += " (" + h.Host.VMType + ")"
		}
		fmt.Fprintf(w, "host: %s, %s\n", clean(name), state)
	}
	writeAutostart(w, h.Autostart)
	if h.Memory.Error != nil {
		writeErr(w, "memory", h.Memory.Error)
	} else if h.Host.Error == nil {
		fmt.Fprintf(w, "memory: %s total, %s available\n", gb(h.Memory.TotalKB), gb(h.Memory.AvailableKB))
		nh := h.NibfinHost
		writeBudget(w, h.Memory.Budget, nh != nil && nh.Installed != nil && !*nh.Installed)
	}
	for _, p := range h.Providers {
		if p.Error != nil {
			writeErr(w, "login "+p.Provider, p.Error)
			continue
		}
		state := "not logged in"
		if p.LoggedIn {
			state = "logged in"
		}
		fmt.Fprintf(w, "login %s: %s\n", p.Provider, state)
	}
}

// writeBudget prints the memory budget of the stations' jobs and its use.
func writeBudget(w io.Writer, b *op.BudgetReport, noStation bool) {
	if b == nil {
		return
	}
	if b.Error != nil {
		writeErr(w, "memory budget", b.Error)
		return
	}
	var what string
	switch b.Kind {
	case op.BudgetSlice:
		what = clean(b.Slice)
	case op.BudgetDedicated:
		what = "dedicated: no limit, host total"
	case op.BudgetMachine:
		what = "podman machine"
	default:
		what = "not limited: the memory and cpu cgroup controllers are not delegated"
		if noStation {
			what = "not limited: no station on this machine"
		}
	}
	fmt.Fprintf(w, "memory budget: %s used of %s (%s)\n", gb(b.UsedKB), gb(b.LimitKB), what)
}

func gb(kb int64) string {
	if kb <= 0 {
		return "?"
	}
	return fmt.Sprintf("%.1f GB", float64(kb)/(1<<20))
}

// shortImage shows the digest of ghcr.io/taco3064/nibfin@sha256:<hex>.
func shortImage(ref string) string {
	_, d, ok := strings.Cut(ref, "@")
	if !ok {
		return clean(ref)
	}
	if len(d) > len("sha256:")+12 {
		d = d[:len("sha256:")+12]
	}
	return d
}

func writeIssues(w io.Writer, issues []status.Issue) {
	for _, is := range issues {
		line := fmt.Sprintf("  #%d %s", is.Number, clean(is.Title))
		if is.Pause {
			line += "  [pause]"
		}
		if is.Pending {
			switch {
			case is.PendingComment != "":
				line += "  [pending " + clean(is.PendingComment) + "]"
			case is.PendingCommentError == nil:
				line += "  [pending (no marked comment)]"
			default:
				line += "  [pending]"
			}
			if is.Repair != nil {
				line += "  [" + clean(is.Repair.State) + ": " + clean(is.Repair.Reason) + "]"
			}
		}
		fmt.Fprintln(w, line)
		writeErr(w, "    pending comment", is.PendingCommentError)
		var open []string
		for _, b := range is.BlockedBy {
			if strings.EqualFold(b.State, "OPEN") {
				open = append(open, fmt.Sprintf("%s#%d %s", clean(b.Repo), b.Number, clean(b.Title)))
			}
		}
		if len(open) > 0 {
			fmt.Fprintf(w, "    blocked by: %s\n", strings.Join(open, ", "))
		}
		writeErr(w, "    blocked by", is.BlockedByError)
		writeJobs(w, is)
	}
}

// clean drops control characters, so text read from GitHub cannot move the
// cursor or recolour the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
